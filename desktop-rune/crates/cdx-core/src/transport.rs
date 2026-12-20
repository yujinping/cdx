//! Transport seam for the app-server protocol. Production uses a child process; tests use
//! an in-memory pair of blocking channels.

use crate::protocol::MAX_LINE_BYTES;
use std::io::{self, BufRead, BufReader, Read, Write};
use std::process::{Child, ChildStdin, ChildStdout, Stdio};
use std::sync::{Arc, Condvar, Mutex};
use std::thread;
use std::time::{Duration, Instant};

pub trait TransportReader: Send {
    /// Returns `None` on EOF.
    fn recv_line(&mut self) -> Result<Option<String>, String>;
}

pub trait TransportWriter: Send {
    fn send_line(&mut self, line: &str) -> Result<(), String>;
    fn close(&mut self);
}

pub struct TransportPair {
    pub reader: Box<dyn TransportReader>,
    pub writer: Box<dyn TransportWriter>,
}

pub fn stdio_pair(binary: &str, extra_env: &[(String, String)]) -> Result<TransportPair, String> {
    let mut cmd = std::process::Command::new(binary);
    cmd.arg("app-server")
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped());
    for (k, v) in extra_env {
        cmd.env(k, v);
    }
    let mut child = cmd.spawn().map_err(|e| format!("启动 codex app-server 失败: {e}"))?;
    let stdin = child.stdin.take().ok_or_else(|| "无法捕获 app-server stdin".to_owned())?;
    let stdout = child.stdout.take().ok_or_else(|| "无法捕获 app-server stdout".to_owned())?;
    if let Some(stderr) = child.stderr.take() {
        thread::spawn(move || {
            let mut reader = BufReader::new(stderr);
            let mut buf = [0u8; 4096];
            while let Ok(n) = reader.read(&mut buf) {
                if n == 0 {
                    break;
                }
                // Drain stderr: a full pipe would otherwise block the child.
            }
        });
    }
    Ok(TransportPair {
        reader: Box::new(StdioReader { reader: BufReader::new(stdout) }),
        writer: Box::new(StdioWriter { stdin: Some(stdin), child, closed: false }),
    })
}

struct StdioReader {
    reader: BufReader<ChildStdout>,
}

impl TransportReader for StdioReader {
    fn recv_line(&mut self) -> Result<Option<String>, String> {
        read_limited_line(&mut self.reader, MAX_LINE_BYTES).map_err(|e| format!("读取 app-server 输出失败: {e}"))
    }
}

struct StdioWriter {
    stdin: Option<ChildStdin>,
    child: Child,
    closed: bool,
}

impl TransportWriter for StdioWriter {
    fn send_line(&mut self, line: &str) -> Result<(), String> {
        let stdin = self.stdin.as_mut().ok_or_else(|| "app-server stdin 已关闭".to_owned())?;
        stdin
            .write_all(line.as_bytes())
            .and_then(|_| stdin.write_all(b"\n"))
            .and_then(|_| stdin.flush())
            .map_err(|e| format!("写入 app-server 失败: {e}"))
    }

    fn close(&mut self) {
        if self.closed {
            return;
        }
        self.closed = true;
        self.stdin.take();
        let deadline = Instant::now() + Duration::from_secs(2);
        loop {
            match self.child.try_wait() {
                Ok(Some(_)) => return,
                Ok(None) if Instant::now() < deadline => thread::sleep(Duration::from_millis(20)),
                _ => break,
            }
        }
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}

impl Drop for StdioWriter {
    fn drop(&mut self) {
        self.close();
    }
}

fn read_limited_line<R: BufRead>(reader: &mut R, limit: usize) -> io::Result<Option<String>> {
    let mut out = Vec::new();
    loop {
        let available = reader.fill_buf()?;
        if available.is_empty() {
            if out.is_empty() {
                return Ok(None);
            }
            break;
        }
        if let Some(pos) = available.iter().position(|&b| b == b'\n') {
            if out.len() + pos > limit {
                return Err(io::Error::new(io::ErrorKind::InvalidData, "JSON-RPC 行超过 64 MiB 上限"));
            }
            out.extend_from_slice(&available[..pos]);
            reader.consume(pos + 1);
            break;
        }
        let len = available.len();
        if out.len() + len > limit {
            return Err(io::Error::new(io::ErrorKind::InvalidData, "JSON-RPC 行超过 64 MiB 上限"));
        }
        out.extend_from_slice(available);
        reader.consume(len);
    }
    if out.last() == Some(&b'\r') {
        out.pop();
    }
    String::from_utf8(out)
        .map(Some)
        .map_err(|e| io::Error::new(io::ErrorKind::InvalidData, e))
}

/// In-memory bidirectional line transport used by deterministic tests.
pub struct MemoryBus {
    sent: Mutex<Vec<String>>,
    sent_cv: Condvar,
    incoming: Mutex<Vec<Option<String>>>,
    incoming_cv: Condvar,
}

pub struct MemoryReader {
    bus: Arc<MemoryBus>,
}

pub struct MemoryWriter {
    bus: Arc<MemoryBus>,
}

pub fn memory_pair() -> (Arc<MemoryBus>, MemoryReader, MemoryWriter) {
    let bus = Arc::new(MemoryBus {
        sent: Mutex::new(Vec::new()),
        sent_cv: Condvar::new(),
        incoming: Mutex::new(Vec::new()),
        incoming_cv: Condvar::new(),
    });
    (bus.clone(), MemoryReader { bus: bus.clone() }, MemoryWriter { bus })
}

impl MemoryBus {
    pub fn push_incoming(&self, line: impl Into<String>) {
        self.incoming.lock().unwrap().push(Some(line.into()));
        self.incoming_cv.notify_all();
    }

    pub fn close_incoming(&self) {
        self.incoming.lock().unwrap().push(None);
        self.incoming_cv.notify_all();
    }

    pub fn recv_sent(&self, timeout: Duration) -> Option<String> {
        let deadline = Instant::now() + timeout;
        let mut sent = self.sent.lock().unwrap();
        loop {
            if !sent.is_empty() {
                return Some(sent.remove(0));
            }
            let now = Instant::now();
            if now >= deadline {
                return None;
            }
            let (guard, _) = self.sent_cv.wait_timeout(sent, deadline - now).unwrap();
            sent = guard;
        }
    }

    pub fn sent_count(&self) -> usize {
        self.sent.lock().unwrap().len()
    }
}

impl TransportReader for MemoryReader {
    fn recv_line(&mut self) -> Result<Option<String>, String> {
        let mut incoming = self.bus.incoming.lock().unwrap();
        loop {
            if !incoming.is_empty() {
                let item = incoming.remove(0);
                return Ok(item);
            }
            incoming = self.bus.incoming_cv.wait(incoming).unwrap();
        }
    }
}

impl TransportWriter for MemoryWriter {
    fn send_line(&mut self, line: &str) -> Result<(), String> {
        self.bus.sent.lock().unwrap().push(line.to_owned());
        self.bus.sent_cv.notify_all();
        Ok(())
    }

    fn close(&mut self) {}
}
