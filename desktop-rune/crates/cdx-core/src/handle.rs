//! The public handle and the event queue shared with the core actor.

use crate::actor::CoreMsg;
use cdx_contract::{Command, CoreHandle, Event};
use std::collections::{HashMap, VecDeque};
use std::sync::mpsc::Sender;
use std::sync::{Arc, Mutex};
use std::thread::JoinHandle;

pub type Notifier = Arc<dyn Fn() + Send + Sync>;

/// When the undrained queue grows past this many entries, `compact` merges repeated deltas and
/// status snapshots so a fast token stream cannot grow the queue without bound.
const COMPACT_THRESHOLD: usize = 64 * 1024;

pub(crate) struct EventQueue {
    events: Mutex<VecDeque<Event>>,
    notifier: Option<Notifier>,
}

impl EventQueue {
    pub(crate) fn new(notifier: Option<Notifier>) -> Self {
        Self { events: Mutex::new(VecDeque::new()), notifier }
    }

    pub(crate) fn push(&self, event: Event) {
        let mut events = self.events.lock().expect("event queue poisoned");
        let was_empty = events.is_empty();
        let added = push_one(&mut events, event);
        if added && events.len() >= COMPACT_THRESHOLD {
            compact(&mut events);
        }
        drop(events);
        if was_empty && added {
            self.wake();
        }
    }

    pub(crate) fn drain(&self) -> Vec<Event> {
        self.events.lock().expect("event queue poisoned").drain(..).collect()
    }

    fn wake(&self) {
        if let Some(notifier) = &self.notifier {
            notifier();
        }
    }
}

/// Coalesce adjacent deltas for the same item, or enqueue the event. Returns `true` when the
/// event was appended (and therefore the queue grew).
fn push_one(events: &mut VecDeque<Event>, event: Event) -> bool {
    if let Event::ItemDelta { thread_id, item_id, delta } = &event {
        if let Some(Event::ItemDelta { thread_id: last_t, item_id: last_i, delta: last_d }) =
            events.back_mut()
        {
            if last_t == thread_id && last_i == item_id {
                last_d.push_str(delta);
                return false;
            }
        }
    }
    events.push_back(event);
    true
}

/// Bound the queue without losing final state: merge every item's deltas within its current
/// stream segment (a segment ends at `ItemUpserted`/`ItemRemoved`/`TurnStarted`/`TurnEnded`),
/// and keep only the latest `ThreadStatusChanged` per thread and the latest `ConnectionState`.
/// Every other event (including `ItemUpserted`) is preserved in its original order.
fn compact(events: &mut VecDeque<Event>) {
    let incoming: Vec<Event> = events.drain(..).collect();
    let mut slots: Vec<Option<Event>> = Vec::with_capacity(incoming.len());
    // (thread, item) -> slot holding the merged delta for the current stream segment
    let mut delta_slots: HashMap<(String, String), usize> = HashMap::new();
    // thread -> slot holding the latest status snapshot
    let mut status_slots: HashMap<String, usize> = HashMap::new();
    let mut connection_slot: Option<usize> = None;

    for event in incoming {
        match event {
            Event::ItemDelta { thread_id, item_id, delta } => {
                let key = (thread_id.0.clone(), item_id.0.clone());
                if let Some(&slot) = delta_slots.get(&key) {
                    if let Some(Event::ItemDelta { delta: merged, .. }) = slots.get_mut(slot).and_then(|entry| entry.as_mut()) {
                        merged.push_str(&delta);
                        continue;
                    }
                }
                delta_slots.insert(key, slots.len());
                slots.push(Some(Event::ItemDelta { thread_id, item_id, delta }));
            }
            Event::ThreadStatusChanged { thread_id, status } => {
                if let Some(old) = status_slots.insert(thread_id.0.clone(), slots.len()) {
                    slots[old] = None;
                }
                slots.push(Some(Event::ThreadStatusChanged { thread_id, status }));
            }
            Event::ConnectionState { state } => {
                if let Some(old) = connection_slot.replace(slots.len()) {
                    slots[old] = None;
                }
                slots.push(Some(Event::ConnectionState { state }));
            }
            Event::ItemUpserted { thread_id, turn_id, item_id, item } => {
                delta_slots.remove(&(thread_id.0.clone(), item_id.0.clone()));
                slots.push(Some(Event::ItemUpserted { thread_id, turn_id, item_id, item }));
            }
            Event::ItemRemoved { thread_id, turn_id, item_id } => {
                delta_slots.remove(&(thread_id.0.clone(), item_id.0.clone()));
                slots.push(Some(Event::ItemRemoved { thread_id, turn_id, item_id }));
            }
            Event::TurnStarted { thread_id, turn_id } => {
                delta_slots.retain(|(thread, _), _| thread != &thread_id.0);
                slots.push(Some(Event::TurnStarted { thread_id, turn_id }));
            }
            Event::TurnEnded { thread_id, turn_id, status } => {
                delta_slots.retain(|(thread, _), _| thread != &thread_id.0);
                slots.push(Some(Event::TurnEnded { thread_id, turn_id, status }));
            }
            other => slots.push(Some(other)),
        }
    }

    *events = slots.into_iter().flatten().collect();
}

pub struct Core {
    pub(crate) tx: Sender<CoreMsg>,
    pub(crate) events: Arc<EventQueue>,
    join: Mutex<Option<JoinHandle<()>>>,
}

impl Core {
    pub(crate) fn new(tx: Sender<CoreMsg>, events: Arc<EventQueue>, join: JoinHandle<()>) -> Self {
        Self { tx, events, join: Mutex::new(Some(join)) }
    }

    pub fn notify(&self) {
        if let Some(notifier) = &self.events.notifier {
            notifier();
        }
    }
}

impl CoreHandle for Core {
    fn send(&self, cmd: Command) {
        let _ = self.tx.send(CoreMsg::Command(cmd));
    }

    fn drain(&self) -> Vec<Event> {
        self.events.drain()
    }
}

impl Drop for Core {
    fn drop(&mut self) {
        let _ = self.tx.send(CoreMsg::Command(Command::Shutdown));
        if let Ok(mut guard) = self.join.lock() {
            if let Some(join) = guard.take() {
                let _ = join.join();
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use cdx_contract::{Item, ItemId, ThreadId, TurnId};

    fn delta(item: &str, text: &str) -> Event {
        Event::ItemDelta {
            thread_id: ThreadId::new("thread"),
            item_id: ItemId::new(item),
            delta: text.to_owned(),
        }
    }

    #[test]
    fn overflowing_delta_queue_compacts_per_item_without_dropping_final_events() {
        let queue = EventQueue::new(None);
        for _ in 0..70_000 {
            queue.push(delta("a", "x"));
            queue.push(Event::ThreadStatusChanged {
                thread_id: ThreadId::new("thread"),
                status: cdx_contract::ThreadStatus::Running,
            });
        }
        queue.push(Event::ItemUpserted {
            thread_id: ThreadId::new("thread"),
            turn_id: TurnId::new("turn"),
            item_id: ItemId::new("a"),
            item: Item::AgentMessage { text: "final".into() },
        });

        let mut events = queue.events.lock().unwrap();
        assert!(events.len() < COMPACT_THRESHOLD, "queue must stay bounded while growing");
        assert!(matches!(events.back(), Some(Event::ItemUpserted { .. })));
        let merged = collect_deltas(&events);
        assert_eq!(merged.len(), 70_000);
        assert!(merged.bytes().all(|byte| byte == b'x'));

        // A compaction pass folds every streamed delta of the item into one entry and collapses
        // repeated status snapshots, while keeping the final full-item event last.
        compact(&mut events);
        assert_eq!(collect_deltas(&events), "x".repeat(70_000));
        assert_eq!(
            events
                .iter()
                .filter(|event| matches!(event, Event::ThreadStatusChanged { .. }))
                .count(),
            1
        );
        assert!(matches!(events.back(), Some(Event::ItemUpserted { .. })));
    }

    fn collect_deltas(events: &VecDeque<Event>) -> String {
        events
            .iter()
            .filter_map(|event| match event {
                Event::ItemDelta { delta, .. } => Some(delta.as_str()),
                _ => None,
            })
            .collect()
    }

    #[test]
    fn compaction_keeps_deltas_separated_by_full_item_updates() {
        let upsert = Event::ItemUpserted {
            thread_id: ThreadId::new("thread"),
            turn_id: TurnId::new("turn"),
            item_id: ItemId::new("a"),
            item: Item::AgentMessage { text: "final".into() },
        };
        let mut events = VecDeque::from(vec![delta("a", "before"), upsert, delta("a", "after")]);
        compact(&mut events);

        let kinds: Vec<&str> = events
            .iter()
            .map(|event| match event {
                Event::ItemDelta { .. } => "delta",
                Event::ItemUpserted { .. } => "upsert",
                _ => "other",
            })
            .collect();
        assert_eq!(kinds, vec!["delta", "upsert", "delta"]);
    }

    #[test]
    fn compaction_keeps_only_latest_thread_status() {
        use cdx_contract::ThreadStatus;
        let mut events = VecDeque::from(vec![
            Event::ThreadStatusChanged {
                thread_id: ThreadId::new("thread"),
                status: ThreadStatus::Running,
            },
            Event::ThreadStatusChanged {
                thread_id: ThreadId::new("thread"),
                status: ThreadStatus::Idle,
            },
        ]);
        compact(&mut events);
        assert_eq!(
            events.iter().collect::<Vec<_>>(),
            vec![&Event::ThreadStatusChanged {
                thread_id: ThreadId::new("thread"),
                status: ThreadStatus::Idle,
            }]
        );
    }
}
