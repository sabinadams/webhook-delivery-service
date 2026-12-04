package delivery

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// post sends the payload to the webhook URL. A 2xx response is success.
// Other responses return an error that includes a short response snippet.
func post(ctx context.Context, client *http.Client, job job, loopbackHost string) error {
	target, err := rewriteLoopback(job.URL, loopbackHost)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(job.Payload))
	if err != nil {
		return err
	}
	body := []byte(job.Payload)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "webhook-delivery-service")
	req.Header.Set("X-Webhook-Id", fmt.Sprintf("%d", job.ID))
	req.Header.Set("X-Webhook-Event", job.Subject)
	req.Header.Set("X-Webhook-Signature", signature(job.Secret, body))

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	message := fmt.Sprintf("http %d", resp.StatusCode)
	if text := strings.Join(strings.Fields(string(snippet)), " "); text != "" {
		message += ": " + text
	}
	if len(message) > 500 {
		message = message[:500]
	}
	return fmt.Errorf("%s", message)
}

// rewriteLoopback points localhost, 127.0.0.1, and ::1 at host, keeping the port and path.
// An empty host leaves the URL unchanged. Other hosts are left unchanged.
func rewriteLoopback(raw, host string) (string, error) {
	if host == "" {
		return raw, nil
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	switch parsed.Hostname() {
	case "localhost", "127.0.0.1", "::1":
	default:
		return raw, nil
	}
	if port := parsed.Port(); port != "" {
		parsed.Host = net.JoinHostPort(host, port)
	} else {
		parsed.Host = host
	}
	return parsed.String(), nil
}

// signature returns the hex HMAC-SHA256 of body, prefixed with "sha256=".
func signature(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}
