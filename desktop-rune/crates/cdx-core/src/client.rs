//! One running `codex app-server` connection: request correlation, notification routing, and
//! graceful shutdown. The reader thread never blocks the core actor.

use crate::protocol::{
    JsonRpcId, JsonRpcMessage, RpcResult, encode_error, encode_request, encode_response, parse_line,
};
use crate::transport::{TransportPair, TransportReader, TransportWriter};
use serde_json::{Value, json};
use std::collections::HashMap;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex, mpsc};
use std::thread;
use std::time::Duration;

#[derive(Clone, Debug)]
pub enum RpcIncoming {
    Notification { method: String, params: Value },
    ServerRequest { id: JsonRpcId, method: String, params: Value },
    ProtocolError { message: String },
    Closed { reason: String },
}

pub struct AppServer {
    writer: Mutex<Box<dyn TransportWriter>>,
    pending: Arc<Mutex<HashMap<JsonRpcId, mpsc::Sender<RpcResult>>>>,
    next_id: AtomicU64,
}

impl AppServer {
    pub fn new(pair: TransportPair, incoming: mpsc::Sender<RpcIncoming>) -> Self {
        let pending: Arc<Mutex<HashMap<JsonRpcId, mpsc::Sender<RpcResult>>>> =
            Arc::new(Mutex::new(HashMap::new()));
        let pending_reader = pending.clone();
        let TransportPair { reader, writer } = pair;
        thread::spawn(move || reader_loop(reader, pending_reader, incoming));
        Self {
            writer: Mutex::new(writer),
            pending,
            next_id: AtomicU64::new(1),
        }
    }

    pub fn request(&self, method: &str, params: Value) -> Result<mpsc::Receiver<RpcResult>, String> {
        let id = JsonRpcId::Number(self.next_id.fetch_add(1, Ordering::Relaxed) as i64);
        let (tx, rx) = mpsc::channel();
        self.pending.lock().unwrap().insert(id.clone(), tx);
        let line = encode_request(&id, method, params);
        let result = self.writer.lock().unwrap().send_line(&line);
        if let Err(err) = result {
            self.pending.lock().unwrap().remove(&id);
            return Err(err);
        }
        Ok(rx)
    }

    /// Issue one request and wait (on the calling thread) for its response. On timeout the
    /// pending entry is removed so the map does not retain a dead waiter.
    pub fn call_blocking(&self, method: &str, params: Value, timeout: Duration) -> RpcResult {
        let id = JsonRpcId::Number(self.next_id.fetch_add(1, Ordering::Relaxed) as i64);
        let (tx, rx) = mpsc::channel();
        self.pending.lock().unwrap().insert(id.clone(), tx);
        let line = encode_request(&id, method, params);
        if let Err(message) = self.writer.lock().unwrap().send_line(&line) {
            self.pending.lock().unwrap().remove(&id);
            return Err(crate::protocol::JsonRpcError { code: -32000, message, data: None });
        }
        match rx.recv_timeout(timeout) {
            Ok(result) => result,
            Err(mpsc::RecvTimeoutError::Timeout) => {
                self.pending.lock().unwrap().remove(&id);
                Err(crate::protocol::JsonRpcError {
                    code: -32001,
                    message: format!("{method} 请求超时"),
                    data: None,
                })
            }
            Err(mpsc::RecvTimeoutError::Disconnected) => {
                self.pending.lock().unwrap().remove(&id);
                Err(crate::protocol::JsonRpcError {
                    code: -32000,
                    message: "app-server 连接已断开".to_owned(),
                    data: None,
                })
            }
        }
    }

    pub fn respond(&self, id: &JsonRpcId, result: Value) -> Result<(), String> {
        let line = encode_response(id, result);
        self.writer.lock().unwrap().send_line(&line)
    }

    pub fn respond_error(&self, id: &JsonRpcId, code: i64, message: &str) -> Result<(), String> {
        let line = encode_error(id, code, message);
        self.writer.lock().unwrap().send_line(&line)
    }

    pub fn initialize_blocking(&self, version: &str) -> RpcResult {
        self.call_blocking(
            "initialize",
            json!({
                "clientInfo": { "name": "codex-web", "title": "CDX", "version": version },
                "capabilities": { "experimentalApi": true, "requestAttestation": false }
            }),
            Duration::from_secs(30),
        )
    }

    pub fn close(&self) {
        self.writer.lock().unwrap().close();
        // Wake every waiter promptly; the reader thread also sends its own close error if it runs.
        self.pending.lock().unwrap().clear();
    }
}

impl Drop for AppServer {
    fn drop(&mut self) {
        self.close();
    }
}

fn reader_loop(
    mut reader: Box<dyn TransportReader>,
    pending: Arc<Mutex<HashMap<JsonRpcId, mpsc::Sender<RpcResult>>>>,
    incoming: mpsc::Sender<RpcIncoming>,
) {
    let reason = loop {
        match reader.recv_line() {
            Ok(Some(line)) => match parse_line(&line) {
                Ok(Some(JsonRpcMessage::Response { id, result })) => {
                    if let Some(tx) = pending.lock().unwrap().remove(&id) {
                        let _ = tx.send(result);
                    }
                }
                Ok(Some(JsonRpcMessage::Notification { method, params })) => {
                    let _ = incoming.send(RpcIncoming::Notification { method, params });
                }
                Ok(Some(JsonRpcMessage::ServerRequest { id, method, params })) => {
                    let _ = incoming.send(RpcIncoming::ServerRequest { id, method, params });
                }
                Ok(None) => {}
                Err(message) => {
                    let _ = incoming.send(RpcIncoming::ProtocolError { message: message.clone() });
                    break message;
                }
            },
            Ok(None) => break "app-server 已退出".to_owned(),
            Err(message) => break message,
        }
    };
    let waiters: Vec<_> = pending.lock().unwrap().drain().map(|(_, tx)| tx).collect();
    for tx in waiters {
        let _ = tx.send(Err(crate::protocol::JsonRpcError {
            code: -32000,
            message: reason.clone(),
            data: None,
        }));
    }
    let _ = incoming.send(RpcIncoming::Closed { reason });
}
