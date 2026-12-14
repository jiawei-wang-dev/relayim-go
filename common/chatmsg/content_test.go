package chatmsg

import (
	"errors"
	"strings"
	"testing"
)

func TestCanonicalDetailAndLegacyCompatibility(t *testing.T) {
	const member = "9223372036854775807"
	d := Detail{Text: "@王 & <陈> \u2028 ☀", Mentions: []string{member}}
	raw, err := Encode(d)
	if err != nil {
		t.Fatal(err)
	}
	if raw != `{"text":"@王 & <陈> \u2028 ☀","mentions":["9223372036854775807"]}` {
		t.Fatalf("client encoding differs: %q", raw)
	}
	got, err := DecodeClient(Rich, raw, true, 7, 0)
	if err != nil || got.Text != d.Text || got.Mentions[0] != member {
		t.Fatalf("round trip: %v", err)
	}
	if Preview(Text, raw) != raw || Preview(Rich, raw) != d.Text || Preview(Comment, raw) != "[评论] "+d.Text {
		t.Fatal("incorrect legacy or rich preview")
	}
	if Preview(Rich, `{"revision":2,"recalled":true}`) != "消息已撤回" {
		t.Fatal("recall missing")
	}
	if _, err = Encode(Detail{Text: strings.Repeat("界", MaxContent/3+1)}); !errors.Is(err, ErrInvalid) {
		t.Fatal("text byte cap ignored")
	}
}

func TestRejectInvalidClientContent(t *testing.T) {
	const valid = `{"text":"@琳","mentions":["8"]}`
	cases := []struct {
		name  string
		kind  int32
		body  string
		group bool
		reply int64
	}{
		{name: "no root", kind: Comment, body: `{"text":"a"}`, group: false, reply: 0},
		{name: "empty", kind: Comment, body: `{"text":" "}`, group: true, reply: 5},
		{name: "bare rich text", kind: Rich, body: `{"text":"a"}`, group: true, reply: 0},
		{name: "private mention", kind: Rich, body: valid, group: false, reply: 0},
		{name: "self", kind: Rich, body: `{"text":"@琳","mentions":["7"]}`, group: true, reply: 0},
		{name: "repeated", kind: Rich, body: `{"text":"@琳 @琳","mentions":["8","8"]}`, group: true, reply: 0},
		{name: "non-decimal", kind: Rich, body: `{"text":"@琳","mentions":["08"]}`, group: true, reply: 0},
		{name: "signed", kind: Rich, body: `{"text":"@琳","mentions":["+8"]}`, group: true, reply: 0},
		{name: "absent token", kind: Rich, body: `{"text":"hello","mentions":["8"]}`, group: true, reply: 0},
		{name: "duplicate field", kind: Comment, body: `{"text":"a","text":"b"}`, group: false, reply: 4},
		{name: "extra body", kind: Rich, body: valid + valid, group: true, reply: 0},
		{name: "forged revision", kind: Comment, body: `{"text":"a","revision":1}`, group: true, reply: 1},
		{name: "forged recall", kind: Comment, body: `{"text":"a","recalled":true}`, group: true, reply: 1},
		{name: "unknown field", kind: Comment, body: `{"text":"a","url":"x"}`, group: false, reply: 1},
		{name: "client chooses URL", kind: Rich, body: `{"file":{"id":"https://invalid.example"}}`, group: false, reply: 0},
		{name: "oversized", kind: Comment, body: strings.Repeat("x", MaxContent+1), group: false, reply: 7},
		{name: "reserved", kind: 2, body: valid, group: true, reply: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DecodeClient(tc.kind, tc.body, tc.group, 7, tc.reply); !errors.Is(err, ErrInvalid) {
				t.Fatal("invalid client detail accepted")
			}
		})
	}
}

func TestAttachmentConstraintAndSummary(t *testing.T) {
	f := &File{ID: strings.Repeat("1", 32), Name: "封面.jpg", Size: MaxFile, MIME: "image/jpeg", SHA256: strings.Repeat("a", 64)}
	raw, err := Encode(Detail{File: f})
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeClient(Rich, raw, false, 1, 0)
	if err != nil || got.File == nil || *got.File != *f || Preview(Rich, raw) != "[图片] 封面.jpg" {
		t.Fatal("lost attachment")
	}
	if _, err = DecodeClient(Comment, raw, false, 1, 2); !errors.Is(err, ErrInvalid) {
		t.Fatal("file as comment accepted")
	}
	f.Size++
	raw, err = Encode(Detail{File: f})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = DecodeClient(Rich, raw, false, 1, 0); !errors.Is(err, ErrInvalid) {
		t.Fatal("oversized file accepted")
	}
}

func BenchmarkDecodeMention(b *testing.B) {
	const raw = `{"text":"@王 周六见","mentions":["9223372036854775807"]}`
	b.ReportAllocs()
	for b.Loop() {
		if _, err := DecodeClient(Rich, raw, true, 1, 0); err != nil {
			b.Fatal(err)
		}
	}
}
