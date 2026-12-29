package cdxclient

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
)

// UploadResponse is the reply of POST /api/upload: the saved file on disk, the
// /api/uploads/<name> URL the UI can render and the generated file name.
type UploadResponse struct {
	OK   bool   `json:"ok"`
	Path string `json:"path"`
	URL  string `json:"url"`
	Name string `json:"name"`
}

// Upload posts raw image bytes to the daemon (POST /api/upload).
//
// The daemon reads the body as-is — this endpoint is NOT multipart — and checks
// Content-Type against image/png, image/jpeg, image/gif and image/webp, with a
// 20MB ceiling. When contentType is empty the first bytes are sniffed.
func (c *Client) Upload(ctx context.Context, contentType string, data []byte) (UploadResponse, error) {
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	var out UploadResponse
	if err := c.Do(ctx, http.MethodPost, pathUpload, bytes.NewReader(data), contentType, &out); err != nil {
		return UploadResponse{}, err
	}
	return out, nil
}

// Uploaded fetches a previously uploaded image (GET /api/uploads/<name>) and
// returns its bytes plus the response Content-Type.
func (c *Client) Uploaded(ctx context.Context, name string) ([]byte, string, error) {
	return c.fetchImage(ctx, pathUploadsPrefix+url.PathEscape(name), nil)
}

// Image fetches an image a conversation refers to (GET /api/image?path=…). The
// path may be an absolute path or a file:// URI, as emitted by app-server.
func (c *Client) Image(ctx context.Context, path string) ([]byte, string, error) {
	return c.fetchImage(ctx, pathImage, url.Values{"path": {path}})
}

// AppIcon fetches the icon of an installed app (GET /api/appicon/<id>).
func (c *Client) AppIcon(ctx context.Context, id string) ([]byte, string, error) {
	return c.fetchImage(ctx, pathAppIconPrefix+url.PathEscape(id), nil)
}

// fetchImage is the shared GET for the daemon's binary image endpoints. Their
// failures are still JSON, so *Error messages stay readable.
func (c *Client) fetchImage(ctx context.Context, path string, q url.Values) ([]byte, string, error) {
	res, err := c.getRaw(ctx, path, q, "image/*")
	if err != nil {
		return nil, "", err
	}
	return res.body, res.header.Get("Content-Type"), nil
}
