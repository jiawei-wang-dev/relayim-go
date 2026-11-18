package wireid

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
)

const WebSocketProtocol = "relayim.string-ids.v1"

func HTTPStringIDs(r *http.Request) bool { return r.URL.Query().Get("idFormat") == "string" }

// NormalizeOfflineRequest lets the generated numeric DTOs validate the same
// exact values as the runtime handler when a browser sends decimal strings.
func NormalizeOfflineRequest(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "invalid message request", http.StatusBadRequest)
			return
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) == nil {
			changed := false
			for _, key := range []string{"sessionId", "lastAckMessageId", "beforeMessageId"} {
				field := fields[key]
				if len(field) == 0 || field[0] != '"' {
					continue
				}
				var id ID
				if err := json.Unmarshal(field, &id); err != nil {
					http.Error(w, "invalid message identifier", http.StatusBadRequest)
					return
				}
				fields[key] = json.RawMessage(strconv.FormatInt(int64(id), 10))
				changed = true
			}
			if changed {
				raw, err = json.Marshal(fields)
				if err != nil {
					http.Error(w, "invalid message request", http.StatusBadRequest)
					return
				}
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		r.ContentLength = int64(len(raw))
		next(w, r)
	}
}

// ID accepts an exact JSON integer or its decimal string representation.
type ID int64

func (id *ID) UnmarshalJSON(data []byte) error {
	raw := string(data)
	if len(data) > 0 && data[0] == '"' {
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || strconv.FormatInt(value, 10) != raw {
		return errors.New("invalid decimal identifier")
	}
	*id = ID(value)
	return nil
}

// StringIDs converts public message JSON without passing any number through float64.
func StringIDs(payload []byte) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("invalid trailing JSON data")
	}
	rewrite(value)
	return json.Marshal(value)
}

func rewrite(value any) {
	switch value := value.(type) {
	case map[string]any:
		for key, field := range value {
			switch key {
			case "messageId", "sessionId", "senderId", "receiverId", "readerUserId",
				"replyId", "replyMessageId", "notificationId", "lastAckMessageId", "lastMessageId", "lastReadMessageId", "nextSessionId",
				"SessionID", "LastMessageID": // Legacy Offline summary fields.
				if number, ok := field.(json.Number); ok {
					value[key] = number.String()
				}
			default:
				rewrite(field)
			}
		}
	case []any:
		for _, item := range value {
			rewrite(item)
		}
	}
}
