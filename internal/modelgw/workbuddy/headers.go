package workbuddy

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
)

type Realm string

const (
	RealmCN     Realm = "cn"
	RealmGlobal Realm = "global"
)

func (r Realm) baseURL() string {
	if r == RealmGlobal {
		return "https://www.workbuddy.ai"
	}
	return "https://copilot.tencent.com"
}

func (r Realm) origin() string {
	if r == RealmGlobal {
		return "https://www.workbuddy.ai"
	}
	return "https://www.codebuddy.cn"
}

func (r Realm) locale() string {
	if r == RealmGlobal {
		return "en-US"
	}
	return "zh-CN"
}

func (r Realm) userAgent() string {
	if r == RealmGlobal {
		return "WorkBuddy/5.5.4 WorkBuddy AI/5.5.4 CLI/2.137.1"
	}
	return "WorkBuddy/5.5.4 WorkBuddy/5.5.4 CLI/2.137.1"
}

func applyBaseHeaders(request *http.Request, realm Realm) {
	request.Header.Set("User-Agent", realm.userAgent())
	request.Header.Set("Accept-Language", realm.locale())
	request.Header.Set("Origin", realm.origin())
	request.Header.Set("Referer", realm.origin()+"/")
	request.Header.Set("X-Requested-With", "XMLHttpRequest")
	request.Header.Set("X-CodeBuddy-Request", "1")
}

func applyCommonHeaders(request *http.Request, realm Realm, credentials Credentials) {
	applyBaseHeaders(request, realm)
	request.Header.Set("Authorization", "Bearer "+credentials.AccessToken)
	request.Header.Set("X-User-Id", credentials.UID)
	request.Header.Set("X-Machine-ID", stableID(credentials.UID, "machine"))
	request.Header.Set("X-Session-ID", stableID(credentials.UID, "session"))
	if realm == RealmGlobal {
		request.Header.Set("X-Domain", "www.workbuddy.ai")
		request.Header.Set("X-No-Enterprise-Id", "1")
	} else if credentials.EnterpriseID != "" {
		request.Header.Set("X-Enterprise-Id", credentials.EnterpriseID)
	} else {
		request.Header.Set("X-No-Enterprise-Id", "1")
		request.Header.Set("X-No-Department-Info", "1")
	}
}

func applyChatHeaders(request *http.Request, realm Realm, credentials Credentials) {
	conversationRequest := randomHex(32)
	messageID := randomHex(32)
	conversationID := randomHex(32)
	applyCommonHeaders(request, realm, credentials)
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Conversation-ID", conversationID)
	request.Header.Set("X-Conversation-Request-ID", conversationRequest)
	request.Header.Set("X-Conversation-Message-ID", messageID)
	request.Header.Set("X-Request-ID", messageID)
	request.Header.Set("X-Root-Request-ID", conversationRequest)
	request.Header.Set("X-Trace-ID", conversationRequest)
	request.Header.Set("X-B3-TraceId", conversationRequest)
	request.Header.Set("X-B3-SpanId", messageID[:16])
	request.Header.Set("X-B3-Sampled", "1")
	request.Header.Set("X-Agent-Purpose", "conversation")
	request.Header.Set("X-IDE-Name", "WorkBuddy")
	request.Header.Set("X-IDE-Type", "WorkBuddy")
	request.Header.Set("X-IDE-Version", "5.5.4")
	request.Header.Set("X-Product", "WorkBuddy")
}

func stableID(uid, purpose string) string {
	sum := sha256.Sum256([]byte("wb2a:" + purpose + ":" + uid))
	return hex.EncodeToString(sum[:18])
}

func randomHex(length int) string {
	data := make([]byte, (length+1)/2)
	if _, err := rand.Read(data); err != nil {
		return strings.Repeat("0", length)
	}
	return hex.EncodeToString(data)[:length]
}
