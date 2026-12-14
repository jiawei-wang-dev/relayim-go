// Package chatmsg defines the canonical chat content shared by Go services.
package chatmsg

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Message types 2 and 3 remain reserved by earlier clients.
const (
	// Text preserves the original unstructured string format.
	Text = 1
	// Rich represents one attachment or a group mention.
	Rich = 4
	// Comment carries a text reply that is also indexed under its parent.
	Comment = 5
	// MaxCommand bounds JSON and query requests before the generated parser.
	MaxCommand = 256 << 10
	// MaxFile bounds one attachment before multipart headers.
	MaxFile = 10 << 20
	// MaxUpload also accounts for bounded multipart headers and framing.
	MaxUpload = MaxFile + (64 << 10)
	// RequestHeader carries the gateway's opaque correlation ID, never a credential.
	RequestHeader = "X-Request-Id"
	// UploadTimeout is the end-to-end gateway budget for an upload.
	UploadTimeout = 60 * time.Second
	// MaxMentions bounds validation and indexing work per message.
	MaxMentions = 20
	// MaxContent is the byte capacity of the existing message TEXT column.
	MaxContent = 65535
)

var (
	// ErrInvalid is safe to classify as a definitive invalid intent.
	ErrInvalid = errors.New("invalid message details")
	_fileID    = regexp.MustCompile(`^[0-9a-f]{32}$`)
	_clientID  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	_digest    = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// ValidFileID checks the opaque random object identifier.
func ValidFileID(id string) bool { return _fileID.MatchString(id) }

// ValidClientID checks the upload idempotency key for HTTP and WebSocket.
func ValidClientID(id string) bool { return _clientID.MatchString(id) }

// File contains the immutable metadata kept in the accepted message.
type File struct {
	ID     string `json:"id" db:"file_id"`
	Name   string `json:"name" db:"file_name"`
	Size   int64  `json:"size" db:"byte_size"`
	MIME   string `json:"mime" db:"media_type"`
	SHA256 string `json:"sha256" db:"digest"`
}

// Detail is the version-one representation of rich content.
type Detail struct {
	Text     string   `json:"text,omitempty"`
	Mentions []string `json:"mentions,omitempty"`
	File     *File    `json:"file,omitempty"`
	// Only the projection service can add these.
	Revision uint32 `json:"revision,omitempty"`
	Recalled bool   `json:"recalled,omitempty"`
}

// DecodeClient validates input before the canonical identity is reserved.
// IDs are decimal strings even inside content to avoid JS number rounding.
func DecodeClient(kind int32, body string, group bool, sender, reply int64) (Detail, error) {
	var d Detail
	if (kind != Rich && kind != Comment) || len(body) > MaxContent || !utf8.ValidString(body) || json.Unmarshal([]byte(body), &d) != nil || d.Recalled || d.Revision != 0 {
		return Detail{}, ErrInvalid
	}
	// Exact re-encoding rejects unknown fields, duplicate keys and alternate
	// spellings in a single comparison. Otherwise a client could
	// render a different file, mention or recall flag than the server validated.
	canonical, err := Encode(d)
	if err != nil || canonical != body {
		return Detail{}, ErrInvalid
	}
	if kind == Comment && (reply <= 0 || d.File != nil) {
		return Detail{}, ErrInvalid
	}
	if f := d.File; f != nil {
		if d.Text != "" || len(d.Mentions) > 0 || !ValidFileID(f.ID) || !_digest.MatchString(f.SHA256) || f.Size < 1 || f.Size > MaxFile || f.Name == "" || f.MIME == "" {
			return Detail{}, ErrInvalid
		}
		return d, nil
	}
	if strings.TrimSpace(d.Text) == "" || (kind == Rich && len(d.Mentions) == 0) {
		return Detail{}, ErrInvalid
	}
	if err = ValidateMentions(d, group, sender); err != nil {
		return Detail{}, err
	}
	return d, nil
}

// ValidateMentions checks canonical decimal IDs before the database checks membership.
func ValidateMentions(d Detail, group bool, sender int64) error {
	if len(d.Mentions) == 0 {
		return nil
	}
	if !group || len(d.Mentions) > MaxMentions || strings.Count(d.Text, "@") < len(d.Mentions) {
		return ErrInvalid
	}
	seen := make(map[string]bool, len(d.Mentions))
	for _, raw := range d.Mentions {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n <= 0 || n == sender || seen[raw] || raw[0] < '1' || raw[0] > '9' {
			return ErrInvalid
		}
		seen[raw] = true
	}
	return nil
}

// Encode fixes field ordering and escaping for durable retry comparisons.
func Encode(d Detail) (string, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(d); err != nil {
		return "", err
	}
	raw := strings.TrimSuffix(out.String(), "\n")
	if len(raw) > MaxContent {
		return "", ErrInvalid
	}
	return raw, nil
}

// Preview returns the same human-readable summary for cold and cached messages.
func Preview(kind int64, raw string) string {
	if kind != Rich && kind != Comment {
		return raw
	}
	var d Detail
	if json.Unmarshal([]byte(raw), &d) != nil {
		return "[消息]"
	}
	switch {
	case d.Recalled:
		return "消息已撤回"
	case d.File != nil:
		if strings.HasPrefix(d.File.MIME, "image/") {
			return "[图片] " + d.File.Name
		}
		return "[文件] " + d.File.Name
	case kind == Comment:
		return "[评论] " + d.Text
	default:
		return d.Text
	}
}
