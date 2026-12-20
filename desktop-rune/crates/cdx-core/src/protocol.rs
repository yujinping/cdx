//! Minimal JSON-RPC 2.0 framing used by `codex app-server`.

use serde_json::{Value, json};
use std::fmt;

pub const MAX_LINE_BYTES: usize = 64 * 1024 * 1024;

#[derive(Clone, Debug, PartialEq, Eq, Hash)]
pub enum JsonRpcId {
    Number(i64),
    String(String),
}

impl JsonRpcId {
    pub fn from_value(value: &Value) -> Option<Self> {
        match value {
            Value::Number(n) => n.as_i64().map(Self::Number),
            Value::String(s) => Some(Self::String(s.clone())),
            _ => None,
        }
    }

    pub fn to_value(&self) -> Value {
        match self {
            Self::Number(n) => json!(n),
            Self::String(s) => json!(s),
        }
    }
}

impl fmt::Display for JsonRpcId {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Number(n) => write!(f, "{n}"),
            Self::String(s) => write!(f, "{s}"),
        }
    }
}

#[derive(Clone, Debug, PartialEq)]
pub struct JsonRpcError {
    pub code: i64,
    pub message: String,
    pub data: Option<Value>,
}

#[derive(Clone, Debug, PartialEq)]
pub enum JsonRpcMessage {
    Response { id: JsonRpcId, result: Result<Value, JsonRpcError> },
    Notification { method: String, params: Value },
    ServerRequest { id: JsonRpcId, method: String, params: Value },
}

pub type RpcResult = Result<Value, JsonRpcError>;

pub fn parse_line(line: &str) -> Result<Option<JsonRpcMessage>, String> {
    let line = line.trim();
    if line.is_empty() {
        return Ok(None);
    }
    let value: Value = serde_json::from_str(line).map_err(|e| format!("JSON-RPC 解析失败: {e}"))?;
    let object = value.as_object().ok_or_else(|| "JSON-RPC 消息必须是对象".to_owned())?;
    let id = object.get("id").and_then(JsonRpcId::from_value);
    if let Some(method) = object.get("method").and_then(Value::as_str) {
        let method = method.to_owned();
        let params = object.get("params").cloned().unwrap_or(Value::Null);
        return match id {
            Some(id) => Ok(Some(JsonRpcMessage::ServerRequest { id, method, params })),
            None => Ok(Some(JsonRpcMessage::Notification { method, params })),
        };
    }
    let id = id.ok_or_else(|| "响应缺少合法 id".to_owned())?;
    if let Some(error) = object.get("error") {
        let code = error.get("code").and_then(Value::as_i64).unwrap_or(-32603);
        let message = error
            .get("message")
            .and_then(Value::as_str)
            .unwrap_or("未知 JSON-RPC 错误")
            .to_owned();
        let data = error.get("data").cloned();
        return Ok(Some(JsonRpcMessage::Response { id, result: Err(JsonRpcError { code, message, data }) }));
    }
    let result = object.get("result").cloned().unwrap_or(Value::Null);
    Ok(Some(JsonRpcMessage::Response { id, result: Ok(result) }))
}

pub fn encode_request(id: &JsonRpcId, method: &str, params: Value) -> String {
    json!({ "jsonrpc": "2.0", "id": id.to_value(), "method": method, "params": params }).to_string()
}

pub fn encode_response(id: &JsonRpcId, result: Value) -> String {
    json!({ "jsonrpc": "2.0", "id": id.to_value(), "result": result }).to_string()
}

pub fn encode_error(id: &JsonRpcId, code: i64, message: &str) -> String {
    json!({ "jsonrpc": "2.0", "id": id.to_value(), "error": { "code": code, "message": message } }).to_string()
}

pub fn encode_notification(method: &str, params: Value) -> String {
    json!({ "jsonrpc": "2.0", "method": method, "params": params }).to_string()
}
