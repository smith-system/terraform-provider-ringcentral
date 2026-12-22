package client

import (
	"bytes"
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

type receivedPart struct {
	filename    string
	contentType string
	content     []byte
}

func readParts(t *testing.T, r *http.Request) map[string]receivedPart {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		t.Fatalf("content type = %q, err = %v", r.Header.Get("Content-Type"), err)
	}
	parts := map[string]receivedPart{}
	reader := multipart.NewReader(r.Body, params["boundary"])
	for {
		p, err := reader.NextPart()
		if err == io.EOF {
			return parts
		}
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(p)
		if err != nil {
			t.Fatal(err)
		}
		parts[p.FormName()] = receivedPart{filename: p.FileName(), contentType: p.Header.Get("Content-Type"), content: content}
	}
}

func TestPostMultipartSendsFieldsAndFileIntact(t *testing.T) {
	audio := []byte{0xff, 0xfb, 0x90, 0x00, '\r', '\n', '-', '-', 0x00, 0x7f}
	var got map[string]receivedPart
	var auth, accept string
	_, c := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		auth, accept = r.Header.Get("Authorization"), r.Header.Get("Accept")
		got = readParts(t, r)
		_, _ = w.Write([]byte(`{"id":7001,"filename":"greeting.mp3"}`))
	})
	var out PromptInfo
	err := c.PostMultipart(context.Background(), Account+"/ivr-prompts", GroupHeavy,
		[]FormPart{
			{Name: "name", Text: "Main greeting"},
			{Name: "answeringRule", JSON: Ref{ID: "business-hours-rule"}},
		},
		FormFile{Field: "attachment", Filename: `main "greeting".mp3`, ContentType: "audio/mpeg", Content: audio}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer tok1" || accept != "application/json" {
		t.Fatalf("authorization = %q, accept = %q", auth, accept)
	}
	if out.ID != "7001" || out.Filename != "greeting.mp3" {
		t.Fatalf("decoded answer = %+v", out)
	}
	if len(got) != 3 {
		t.Fatalf("parts = %d, want 3", len(got))
	}
	if name := got["name"]; string(name.content) != "Main greeting" || name.filename != "" || name.contentType != "" {
		t.Fatalf("text part = %+v", name)
	}
	if rule := got["answeringRule"]; string(rule.content) != `{"id":"business-hours-rule"}` || rule.contentType != "application/json" || rule.filename != "" {
		t.Fatalf("JSON part = %+v", rule)
	}
	file := got["attachment"]
	if file.filename != `main "greeting".mp3` || file.contentType != "audio/mpeg" || !bytes.Equal(file.content, audio) {
		t.Fatalf("file part = %+v", file)
	}
}

func TestPostMultipartRetriesWithTheSameBodyAfterARateLimit(t *testing.T) {
	audio := []byte("RIFF\x00\x00\x00\x00WAVE")
	calls := 0
	f, c := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		parts := readParts(t, r)
		if !bytes.Equal(parts["binary"].content, audio) || string(parts["type"].content) != "Voicemail" {
			t.Errorf("call %d received %+v", calls, parts)
		}
		if calls == 1 {
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	})
	err := c.PostMultipart(context.Background(), Account+"/extension/1001/greeting", GroupHeavy,
		[]FormPart{{Name: "type", Text: "Voicemail"}},
		FormFile{Field: "binary", Filename: "voicemail.wav", ContentType: "audio/wav", Content: audio}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(f.slept) != 1 {
		t.Fatalf("calls = %d, slept = %v", calls, f.slept)
	}
}

func TestPostMultipartReportsTheAPIError(t *testing.T) {
	_, c := newFake(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errorCode":"CMN-101","message":"Parameter [attachment] value is invalid"}`))
	})
	err := c.PostMultipart(context.Background(), Account+"/ivr-prompts", GroupHeavy, nil,
		FormFile{Field: "attachment", Filename: "empty.mp3", ContentType: "audio/mpeg"}, nil)
	if err == nil || !strings.Contains(err.Error(), "CMN-101 Parameter [attachment] value is invalid") {
		t.Fatalf("err = %v", err)
	}
}

func TestMultipartValidatesItsInput(t *testing.T) {
	if _, _, err := Multipart(nil, FormFile{Field: "attachment"}); err == nil {
		t.Fatal("expected an error without a file name")
	}
	if _, _, err := Multipart([]FormPart{{Text: "x"}}, FormFile{Field: "binary", Filename: "a.wav"}); err == nil {
		t.Fatal("expected an error for a field without a name")
	}
	if _, _, err := Multipart([]FormPart{{Name: "bad", JSON: func() {}}}, FormFile{Field: "binary", Filename: "a.wav"}); err == nil {
		t.Fatal("expected an error for a value that is not JSON")
	}
	contentType, body, err := Multipart(nil, FormFile{Field: "binary", Filename: "a.bin", Content: []byte("x")})
	if err != nil || !strings.HasPrefix(contentType, "multipart/form-data; boundary=") || !bytes.Contains(body, []byte("application/octet-stream")) {
		t.Fatalf("content type = %q, err = %v, body = %q", contentType, err, body)
	}
}
