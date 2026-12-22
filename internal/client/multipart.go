package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
)

// FormPart is one named field of a multipart form, sent as plain text or, when JSON is set, as a JSON document.
type FormPart struct {
	Name string
	Text string
	JSON any
}

// FormFile is the file part of a multipart form.
type FormFile struct {
	Field       string
	Filename    string
	ContentType string
	Content     []byte
}

var quoteEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// Multipart encodes the fields and the file as multipart/form-data and returns the content type with its boundary.
func Multipart(parts []FormPart, file FormFile) (string, []byte, error) {
	if file.Field == "" || file.Filename == "" {
		return "", nil, errors.New("a multipart file needs a field name and a file name")
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, p := range parts {
		if p.Name == "" {
			return "", nil, errors.New("a multipart field needs a name")
		}
		if p.JSON == nil {
			if err := w.WriteField(p.Name, p.Text); err != nil {
				return "", nil, err
			}
			continue
		}
		doc, err := json.Marshal(p.JSON)
		if err != nil {
			return "", nil, fmt.Errorf("encoding multipart field %q: %w", p.Name, err)
		}
		header := textproto.MIMEHeader{}
		header.Set("Content-Disposition", `form-data; name="`+quoteEscaper.Replace(p.Name)+`"`)
		header.Set("Content-Type", "application/json")
		if err := writePart(w, header, doc); err != nil {
			return "", nil, err
		}
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", multipart.FileContentDisposition(file.Field, file.Filename))
	contentType := file.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	header.Set("Content-Type", contentType)
	if err := writePart(w, header, file.Content); err != nil {
		return "", nil, err
	}
	if err := w.Close(); err != nil {
		return "", nil, err
	}
	return w.FormDataContentType(), buf.Bytes(), nil
}

func writePart(w *multipart.Writer, header textproto.MIMEHeader, content []byte) error {
	part, err := w.CreatePart(header)
	if err != nil {
		return err
	}
	_, err = part.Write(content)
	return err
}

// PostMultipart uploads one file with its form fields and decodes the answer into out when out is not nil.
func (c *Client) PostMultipart(ctx context.Context, path, group string, parts []FormPart, file FormFile, out any) error {
	contentType, body, err := Multipart(parts, file)
	if err != nil {
		return err
	}
	_, err = c.DoBody(ctx, http.MethodPost, path, group, contentType, body, out)
	return err
}
