// Package cloudinary stores menu photos on Cloudinary. Uploads are SIGNED here on the server, so the secret never
// reaches a browser, and the folder is always chosen by the server from the signed-in restaurant (never from the request).
package cloudinary

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	Cloud, Key, Secret string
	HTTP               *http.Client
}

// FromEnv returns nil when Cloudinary is not set up (local development and the check scripts then keep photos in the database).
func FromEnv() *Client {
	c := &Client{
		Cloud: strings.TrimSpace(os.Getenv("CLOUDINARY_CLOUD_NAME")), Key: strings.TrimSpace(os.Getenv("CLOUDINARY_API_KEY")),
		Secret: strings.TrimSpace(os.Getenv("CLOUDINARY_API_SECRET")), HTTP: &http.Client{Timeout: 30 * time.Second},
	}
	if c.Cloud == "" || c.Key == "" || c.Secret == "" {
		return nil
	}
	return c
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// TenantFolder is where ALL photos of one restaurant (brand) live: pos/<name>-<first 8 of its id>/items.
// The id part never changes, so renaming the restaurant never loses or mixes photos.
func TenantFolder(brandID, brandName string) string {
	slug := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(brandName), "-"), "-")
	if len(slug) > 30 {
		slug = strings.Trim(slug[:30], "-")
	}
	if slug == "" {
		slug = "brand"
	}
	id := strings.ReplaceAll(brandID, "-", "")
	if len(id) > 8 {
		id = id[:8]
	}
	return "pos/" + slug + "-" + id + "/items"
}

// sign is Cloudinary's rule: sort the parameters, join as k=v&k=v, append the secret, SHA-1.
func sign(params map[string]string, secret string) string {
	keys := make([]string, 0, len(params))
	for k, v := range params {
		if v != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + params[k]
	}
	sum := sha1.Sum([]byte(strings.Join(parts, "&") + secret))
	return hex.EncodeToString(sum[:])
}

// DeliveryURL is the address customers' phones load: auto format, auto quality, at most 640px wide.
func (c *Client) DeliveryURL(publicID string, version int64) string {
	return fmt.Sprintf("https://res.cloudinary.com/%s/image/upload/f_auto,q_auto,w_640,c_limit/v%d/%s", c.Cloud, version, publicID)
}

type Uploaded struct {
	PublicID string
	URL      string
}

// Upload puts one picture into folder with the given name (overwriting the same name, so replacing a photo keeps one file).
func (c *Client) Upload(ctx context.Context, folder, name string, data []byte) (*Uploaded, error) {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	params := map[string]string{"folder": folder, "overwrite": "true", "public_id": name, "timestamp": ts}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range params {
		_ = mw.WriteField(k, v)
	}
	_ = mw.WriteField("api_key", c.Key)
	_ = mw.WriteField("signature", sign(params, c.Secret))
	fw, err := mw.CreateFormFile("file", name)
	if err != nil {
		return nil, err
	}
	_, _ = fw.Write(data)
	_ = mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.cloudinary.com/v1_1/"+url.PathEscape(c.Cloud)+"/image/upload", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	var out struct {
		PublicID string `json:"public_id"`
		Version  int64  `json:"version"`
		Error    *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := c.do(req, &out); err != nil {
		return nil, err
	}
	if out.Error != nil {
		return nil, errors.New("cloudinary: " + out.Error.Message)
	}
	return &Uploaded{PublicID: out.PublicID, URL: c.DeliveryURL(out.PublicID, out.Version)}, nil
}

// Destroy removes a picture (and clears it from the CDN).
func (c *Client) Destroy(ctx context.Context, publicID string) error {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	params := map[string]string{"invalidate": "true", "public_id": publicID, "timestamp": ts}
	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	form.Set("api_key", c.Key)
	form.Set("signature", sign(params, c.Secret))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.cloudinary.com/v1_1/"+url.PathEscape(c.Cloud)+"/image/destroy", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out struct {
		Result string `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := c.do(req, &out); err != nil {
		return err
	}
	if out.Error != nil {
		return errors.New("cloudinary: " + out.Error.Message)
	}
	return nil
}

func (c *Client) do(req *http.Request, out any) error {
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("cloudinary is not reachable: %w", err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("cloudinary answered %d", res.StatusCode)
	}
	return nil
}
