package ledger

import (
	"bytes"
	"errors"
	"mime"
	"mime/multipart"
	"net/textproto"
	"path/filepath"
	"strings"
)

func mcpMultipart(data []byte, filename, contentType string, fields map[string]string) (*bytes.Reader, string, error) {
	if filename == "" || strings.ContainsAny(filename, "\r\n\\/") {
		return nil, "", errors.New("上传附件需要不含路径的 filename")
	}
	if strings.ContainsAny(contentType, "\r\n") {
		return nil, "", errors.New("文件 content_type 无效")
	}
	if _, _, e := mime.ParseMediaType(contentType); e != nil {
		return nil, "", errors.New("文件 content_type 无效")
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		if key != "request_id" {
			return nil, "", errors.New("不支持的文件附加字段")
		}
		if e := writer.WriteField(key, value); e != nil {
			return nil, "", e
		}
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": filepath.Base(filename)}))
	header.Set("Content-Type", contentType)
	part, e := writer.CreatePart(header)
	if e != nil {
		return nil, "", e
	}
	if _, e = part.Write(data); e != nil {
		return nil, "", e
	}
	if e = writer.Close(); e != nil {
		return nil, "", e
	}
	return bytes.NewReader(body.Bytes()), writer.FormDataContentType(), nil
}
