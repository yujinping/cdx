use cdx_core::client::{AppServer, RpcIncoming};
use cdx_core::transport::{memory_pair, TransportPair};
use serde_json::{Value, json};
use std::sync::mpsc;
use std::time::Duration;

fn setup() -> (std::sync::Arc<cdx_core::transport::MemoryBus>, mpsc::Receiver<RpcIncoming>, AppServer) {
    let (bus, reader, writer) = memory_pair();
    let (tx, rx) = mpsc::channel();
    let server = AppServer::new(TransportPair { reader: Box::new(reader), writer: Box::new(writer) }, tx);
    (bus, rx, server)
}

fn sent_json(bus: &cdx_core::transport::MemoryBus) -> Value {
    let line = bus.recv_sent(Duration::from_secs(1)).expect("request was written");
    serde_json::from_str(&line).unwrap()
}

#[test]
fn request_response_correlation_and_notifications() {
    let (bus, incoming, server) = setup();
    let rx = server.request("thread/list", json!({"limit": 1})).unwrap();
    let req = sent_json(&bus);
    let id = req["id"].clone();
    bus.push_incoming(&json!({"jsonrpc":"2.0","id":id,"result":{"data":[]}}).to_string());
    assert_eq!(rx.recv_timeout(Duration::from_secs(1)).unwrap().unwrap(), json!({"data":[]}));
    bus.push_incoming(&json!({"jsonrpc":"2.0","method":"turn/started","params":{"threadId":"t"}}).to_string());
    match incoming.recv_timeout(Duration::from_secs(1)).unwrap() {
        RpcIncoming::Notification { method, params } => {
            assert_eq!(method, "turn/started");
            assert_eq!(params["threadId"], "t");
        }
        other => panic!("unexpected {other:?}"),
    }
}

#[test]
fn server_request_response_uses_original_id() {
    let (bus, incoming, server) = setup();
    bus.push_incoming(&json!({"jsonrpc":"2.0","id":"srv-7","method":"item/tool/requestUserInput","params":{}}).to_string());
    match incoming.recv_timeout(Duration::from_secs(1)).unwrap() {
        RpcIncoming::ServerRequest { id, method, .. } => {
            assert_eq!(method, "item/tool/requestUserInput");
            server.respond(&id, json!({"answers": {}})).unwrap();
        }
        other => panic!("unexpected {other:?}"),
    }
    let response = sent_json(&bus);
    assert_eq!(response["id"], "srv-7");
    assert!(response.get("result").is_some());
}

#[test]
fn number_and_string_ids_do_not_cross_responses() {
    let (bus, _incoming, server) = setup();
    let rx = server.request("thread/read", json!({})).unwrap();
    let req = sent_json(&bus);
    let number = req["id"].as_i64().unwrap();
    bus.push_incoming(&json!({"jsonrpc":"2.0","id":number.to_string(),"result":{"wrong":true}}).to_string());
    assert!(rx.recv_timeout(Duration::from_millis(50)).is_err());
    bus.push_incoming(&json!({"jsonrpc":"2.0","id":number,"result":{"right":true}}).to_string());
    assert_eq!(rx.recv_timeout(Duration::from_secs(1)).unwrap().unwrap(), json!({"right":true}));
}

#[test]
fn eof_fails_pending_requests_and_reports_closed() {
    let (bus, incoming, server) = setup();
    let rx = server.request("thread/list", json!({})).unwrap();
    let _ = sent_json(&bus);
    bus.close_incoming();
    assert!(rx.recv_timeout(Duration::from_secs(1)).unwrap().is_err());
    let mut closed = false;
    for _ in 0..3 {
        if let Ok(RpcIncoming::Closed { .. }) = incoming.recv_timeout(Duration::from_secs(1)) {
            closed = true;
            break;
        }
    }
    assert!(closed);
}

#[test]
fn protocol_error_is_reported_and_generates_closed() {
    let (bus, incoming, server) = setup();
    let _ = server.request("thread/list", json!({})).unwrap();
    let _ = sent_json(&bus);
    bus.push_incoming("not json");
    let mut saw_error = false;
    let mut saw_closed = false;
    for _ in 0..3 {
        match incoming.recv_timeout(Duration::from_secs(1)).unwrap() {
            RpcIncoming::ProtocolError { .. } => saw_error = true,
            RpcIncoming::Closed { .. } => {
                saw_closed = true;
                break;
            }
            _ => {}
        }
    }
    assert!(saw_error && saw_closed);
}

#[test]
fn initialize_sends_expected_handshake() {
    let (bus, _incoming, server) = setup();
    bus.push_incoming(&json!({"jsonrpc":"2.0","id":1,"result":{}}).to_string());
    // Push response before request is written is fine: start a reader first via thread.
    let result = server.initialize_blocking("0.1.0");
    assert!(result.is_ok());
    let req = sent_json(&bus);
    assert_eq!(req["method"], "initialize");
    assert_eq!(req["params"]["clientInfo"]["name"], "codex-web");
    assert_eq!(req["params"]["capabilities"]["experimentalApi"], true);
}
