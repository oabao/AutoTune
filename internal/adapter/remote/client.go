package remote

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
)

// HTTPClient 是外部插件 HTTP JSON-RPC 客户端（POST /invoke + GET /healthz）。
type HTTPClient struct {
	baseURL string
	token   string
	client  *http.Client
}

// NewHTTPClient 构造客户端。port<=0 时表示「死客户端」（供 error/disabled 态占位）。
func NewHTTPClient(port int, token string, timeout time.Duration) *HTTPClient {
	if timeout <= 0 {
		timeout = 300 * time.Second
	}
	return &HTTPClient{
		baseURL: fmt.Sprintf("http://127.0.0.1:%d", port),
		token:   token,
		client:  &http.Client{Timeout: timeout},
	}
}

// invokeRequest 是线协议请求体（POST /invoke {method, request_id, context}）。
type invokeRequest struct {
	Method    string           `json:"method"`
	RequestID string           `json:"request_id"`
	Context   *adapter.Context `json:"context"`
}

// Invoke 转发单次方法调用，返回 Result。
//
// 错误语义：200 + Result.status=FAILED = 业务失败（返回 (result, nil)）；
// 非 200 / 连接失败 / 超时 = 传输失败（返回 (nil, err)）。
func (c *HTTPClient) Invoke(method string, ctx *adapter.Context) (*adapter.Result, error) {
	body, err := json.Marshal(invokeRequest{
		Method:    method,
		RequestID: newRequestID(),
		Context:   ctx,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, c.baseURL+"/invoke", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("插件返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	var res adapter.Result
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, fmt.Errorf("解析插件响应失败: %w", err)
	}
	return &res, nil
}

// Healthz 执行就绪探测（GET /healthz → 200 {"ok":true}）。
func (c *HTTPClient) Healthz() error {
	req, err := http.NewRequest(http.MethodGet, c.baseURL+"/healthz", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz 返回 HTTP %d", resp.StatusCode)
	}
	var body struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return err
	}
	if !body.OK {
		return errors.New("healthz ok=false")
	}
	return nil
}

func newRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "req-" + hex.EncodeToString(b)
}
