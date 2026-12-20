use cdx_core::protocol::*;
use cdx_core::transport::{memory_pair, TransportReader, TransportWriter};
use serde_json::json;
use std::time::Duration;

#[test]
fn ids_keep_number_and_string_apart() {
    let a = JsonRpcId::from_value(&json!(7)).unwrap();
    let b = JsonRpcId::from_value(&json!("7")).unwrap();
    assert_ne!(a, b);
    assert_eq!(JsonRpcId::from_value(&a.to_value()), Some(a));
    assert_eq!(JsonRpcId::from_value(&b.to_value()), Some(b));
}

#[test]
fn parses_response_notification_and_server_request() {
    let msg = parse_line(r#"{"jsonrpc":"2.0","id":3,"result":{"ok":true}}"#).unwrap().unwrap();
    match msg {
        JsonRpcMessage::Response { id, result } => {
            assert_eq!(id, JsonRpcId::Number(3));
            assert_eq!(result.unwrap(), json!({"ok": true}));
        }
        other => panic!("unexpected {other:?}"),
    }
    let msg = parse_line(r#"{"jsonrpc":"2.0","method":"turn/started","params":{"threadId":"t"}}"#).unwrap().unwrap();
    assert!(matches!(msg, JsonRpcMessage::Notification { ref method, .. } if method == "turn/started"));
    let msg = parse_line(r#"{"jsonrpc":"2.0","id":"srv-1","method":"item/tool/requestUserInput","params":{}}"#).unwrap().unwrap();
    assert!(matches!(msg, JsonRpcMessage::ServerRequest { id: JsonRpcId::String(_), .. }));
}

#[test]
fn response_errors_are_preserved() {
    let msg = parse_line(r#"{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"nope"}}"#).unwrap().unwrap();
    match msg {
        JsonRpcMessage::Response { result: Err(err), .. } => {
            assert_eq!(err.code, -32601);
            assert_eq!(err.message, "nope");
        }
        other => panic!("unexpected {other:?}"),
    }
}

#[test]
fn unknown_fields_and_blank_lines_are_ignored() {
    assert_eq!(parse_line("   ").unwrap(), None);
    let msg = parse_line(r#"{"jsonrpc":"2.0","id":1,"result":{},"extra":true}"#).unwrap().unwrap();
    assert!(matches!(msg, JsonRpcMessage::Response { .. }));
}

#[test]
fn encodes_requests_responses_and_notifications() {
    let id = JsonRpcId::Number(12);
    let line = encode_request(&id, "thread/list", json!({"limit": 10}));
    let parsed: serde_json::Value = serde_json::from_str(&line).unwrap();
    assert_eq!(parsed["id"], 12);
    assert_eq!(parsed["method"], "thread/list");
    let line = encode_response(&id, json!({"ok": true}));
    assert!(line.contains("\"result\""));
    let errors = encode_error(&id, -32601, "no");
    assert!(errors.contains("-32601"));
    let note = encode_notification("turn/started", json!({}));
    assert!(note.contains("turn/started"));
}

#[test]
fn memory_transport_moves_lines_both_ways() {
    let (bus, mut reader, mut writer) = memory_pair();
    writer.send_line("hello").unwrap();
    assert_eq!(bus.recv_sent(Duration::from_millis(200)).as_deref(), Some("hello"));
    bus.push_incoming("world");
    assert_eq!(reader.recv_line().unwrap().as_deref(), Some("world"));
    bus.close_incoming();
    assert_eq!(reader.recv_line().unwrap(), None);
}
