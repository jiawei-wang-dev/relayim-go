package chat

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jiawei-wang-dev/relayim-go/common/chatmsg"
	"github.com/jiawei-wang-dev/relayim-go/service/user/social"
)

func safeName(name string) bool {
	return strings.TrimSpace(name) != "" && name != "." && name != ".." && len(name) <= 255 && utf8.ValidString(name) &&
		!strings.ContainsAny(name, "/\\") && strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0
}

func checksum(data []byte) string {
	d := sha256.Sum256(data)
	return hex.EncodeToString(d[:])
}

// readAttachment treats a length as an allocation hint, never as proof of
// size. The extra byte detects an oversized upload even without a length.
func readAttachment(source io.Reader, hint int64) ([]byte, error) {
	var data bytes.Buffer
	if hint > 0 && hint <= chatmsg.MaxUpload {
		// ReadFrom needs this much space to probe for EOF without growing.
		data.Grow(int(min(hint, chatmsg.MaxFile)) + bytes.MinRead + 1)
	}
	_, err := data.ReadFrom(io.LimitReader(source, chatmsg.MaxFile+1))
	var limit *http.MaxBytesError
	if data.Len() > chatmsg.MaxFile || errors.As(err, &limit) {
		return nil, errLimit
	}
	if err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}

func newFile(name string, data []byte) (chatmsg.File, error) {
	if len(data) < 1 || len(data) > chatmsg.MaxFile {
		return chatmsg.File{}, errLimit
	}
	if !safeName(name) {
		return chatmsg.File{}, chatmsg.ErrInvalid
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return chatmsg.File{}, err
	}
	mt := http.DetectContentType(data)
	switch mt {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
	default:
		mt = "application/octet-stream"
	}
	return chatmsg.File{ID: hex.EncodeToString(raw), Name: name, Size: int64(len(data)), MIME: mt, SHA256: checksum(data)}, nil
}

func (h *Handler) upload(w http.ResponseWriter, r *http.Request, user int64) (chatmsg.File, error) {
	var zero chatmsg.File
	ctx, q := r.Context(), r.URL.Query()
	sid, err := number(q.Get("sessionId"), false)
	client := q.Get("clientMessageId")
	if err != nil || !chatmsg.ValidClientID(client) {
		return zero, chatmsg.ErrInvalid
	}
	membership, err := member(ctx, h.db, user, sid, false)
	if err != nil {
		return zero, err
	}
	if membership.Kind == social.SessionSingle {
		if err = canSendDirect(ctx, h.db, user, sid); err != nil {
			return zero, err
		}
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		return zero, errBusy
	}
	r.Body = http.MaxBytesReader(w, r.Body, chatmsg.MaxUpload)
	reader, err := r.MultipartReader()
	if err != nil {
		return zero, chatmsg.ErrInvalid
	}
	part, err := reader.NextPart()
	if err != nil || part.FormName() != "file" {
		return zero, chatmsg.ErrInvalid
	}
	_, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
	if err != nil || !safeName(params["filename"]) {
		return zero, chatmsg.ErrInvalid
	}
	data, err := readAttachment(part, r.ContentLength)
	if err != nil {
		return zero, err
	}
	if _, err = reader.NextPart(); err != io.EOF {
		return zero, chatmsg.ErrInvalid
	}
	meta, err := newFile(params["filename"], data)
	if err != nil {
		return zero, err
	}
	// Reserve before touching MinIO. Concurrent retries can only write the
	// same verified bytes under one key. A failed PUT leaves a resumable row.
	_, err = h.db.ExecCtx(ctx, `INSERT INTO chat_attachment
        (file_id,sender_id,session_id,client_message_id,file_name,byte_size,media_type,digest)
        VALUES(?,?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE file_id=file_id`,
		meta.ID, user, sid, client, meta.Name, meta.Size, meta.MIME, meta.SHA256)
	if err != nil {
		return zero, err
	}
	var saved struct {
		chatmsg.File
		Session int64 `db:"session_id"`
		Ready   bool  `db:"is_ready"`
	}
	err = h.db.QueryRowCtx(ctx, &saved, `SELECT file_id,file_name,byte_size,media_type,digest,
      session_id,ready_at IS NOT NULL AS is_ready FROM chat_attachment
      WHERE sender_id=? AND client_message_id=?`, user, client)
	if err != nil {
		return zero, err
	}
	meta.ID = saved.ID
	if meta != saved.File || sid != saved.Session {
		return zero, errConflict
	}
	if saved.Ready {
		return meta, nil
	}
	if err = h.objects.PutChat(ctx, h.bucket, "chat/"+meta.ID, data); err != nil {
		return zero, err
	}
	if _, err = h.db.ExecCtx(ctx, "UPDATE chat_attachment SET ready_at=UTC_TIMESTAMP(3) WHERE file_id=? AND ready_at IS NULL", meta.ID); err != nil {
		return zero, err
	}
	return meta, nil
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request, user int64) error {
	ctx, q := r.Context(), r.URL.Query()
	sid, err := number(q.Get("sessionId"), false)
	id := q.Get("fileId")
	if err != nil || !chatmsg.ValidFileID(id) {
		return chatmsg.ErrInvalid
	}
	var f chatmsg.File
	// Publication links the object and message in one Store transaction.
	// A reserved upload alone grants no download access, even to its sender.
	err = h.db.QueryRowCtx(ctx, &f, `SELECT a.file_id,a.file_name,a.byte_size,a.media_type,a.digest FROM chat_attachment a
 JOIN user_session u ON u.session_id=a.session_id AND u.user_id=? AND u.status=0
 JOIN session s ON s.session_id=u.session_id AND s.status=0
 LEFT JOIN chat_revision v ON v.message_id=a.message_id
 WHERE a.file_id=? AND a.session_id=? AND a.message_id IS NOT NULL AND a.ready_at IS NOT NULL AND v.message_id IS NULL`, user, id, sid)
	if err != nil {
		return err
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		return errBusy
	}
	stream, err := h.objects.ReadChat(ctx, h.bucket, "chat/"+f.ID)
	if err != nil {
		return err
	}
	// Verify before sending response headers. A truncated object is retryable.
	data, readErr := readAttachment(stream, f.Size)
	if errors.Is(readErr, errLimit) {
		readErr = errors.New("oversized stored attachment")
	}
	if err = errors.Join(readErr, stream.Close()); err != nil {
		return err
	}
	if int64(len(data)) != f.Size || checksum(data) != f.SHA256 {
		return errors.New("object integrity mismatch")
	}
	w.Header().Set("Content-Type", f.MIME)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": f.Name}))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	if _, err = w.Write(data); err != nil {
		// Headers are already committed. Never append a JSON error to a file.
		h.logFailure(r, err, http.StatusBadGateway)
	}
	return nil
}
