package tenantboot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/CarlSinclair/csuit-libs/logger"
)

const socketTimeout = 15 * time.Second

// socketClient is built per call, so it must not keep connections alive: an
// idle one would stay open, with its goroutines, for the life of the process.
func socketClient(socketPath string, timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", socketPath)
			},
		},
	}
}

func PostJSON(socketPath, path string, reqBody, respBody any) error {
	return PostJSONWithin(socketPath, path, socketTimeout, reqBody, respBody)
}

// PostJSONWithin is PostJSON for a verb that can take longer than usual.
func PostJSONWithin(socketPath, path string, timeout time.Duration, reqBody, respBody any) error {
	var body bytes.Buffer
	if reqBody != nil {
		if err := json.NewEncoder(&body).Encode(reqBody); err != nil {
			logger.Error("bootstrap socket: encode request FAILED path=%q err=%v", path, err)
			return err
		}
	}
	resp, err := socketClient(socketPath, timeout).Post("http://unix"+path, "application/json", &body)
	if err != nil {
		logger.PersistentNet("bootstrap.post."+path, 3, 10*time.Minute, err, "bootstrap socket: request FAILED path=%q err=%v", path, err)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		logger.Error("bootstrap socket: non-2xx path=%q status=%d", path, resp.StatusCode)
		return fmt.Errorf("controller returned %d for %s", resp.StatusCode, path)
	}
	if respBody == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(respBody); err != nil {
		logger.Error("bootstrap socket: decode response FAILED path=%q err=%v", path, err)
		return err
	}
	return nil
}

type PlatformSendResponse struct {
	OK       bool   `json:"ok"`
	Fallback bool   `json:"fallback"`
	Code     string `json:"code"`
}

func SendViaPlatformBot(socketPath, chatID, message, parseMode string) (delivered bool, err error) {
	var resp PlatformSendResponse
	body := map[string]string{"chat_id": chatID, "text": message}
	if parseMode != "" {
		body["parse_mode"] = parseMode
	}
	if err := PostJSON(socketPath, "/self/telegram-send", body, &resp); err != nil {
		return false, err
	}
	if resp.OK {
		return true, nil
	}
	if resp.Fallback {
		return false, nil
	}
	return false, fmt.Errorf("platform bot send refused: %s", resp.Code)
}

// PlatformPhoto asks the controller for the profile photo of a chat the platform
// bot knows. It is nil when the account has none.
func PlatformPhoto(socketPath, chatID string) ([]byte, error) {
	var resp struct {
		OK    bool   `json:"ok"`
		Code  string `json:"code"`
		Photo []byte `json:"photo_base64"`
	}
	if err := PostJSON(socketPath, "/self/telegram-photo", map[string]string{"chat_id": chatID}, &resp); err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, fmt.Errorf("platform bot photo refused: %s", resp.Code)
	}
	return resp.Photo, nil
}

func RequestHubAction(socketPath, reason, mode string) error {
	var resp struct {
		OK   bool   `json:"ok"`
		Mode string `json:"mode"`
	}
	if err := PostJSON(socketPath, "/self/request-restart", map[string]string{"reason": reason, "mode": mode}, &resp); err != nil {
		logger.Error("RequestHubAction: %s request failed reason=%q err=%v", mode, reason, err)
		return err
	}
	if !resp.OK {
		err := fmt.Errorf("controller declined %s request reason=%q", mode, reason)
		logger.Error("RequestHubAction: %v", err)
		return err
	}
	logger.Info("RequestHubAction: controller accepted %s reason=%q", mode, reason)
	return nil
}
