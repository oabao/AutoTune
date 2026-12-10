// worker 侧 HTTP 客户端（标准库 net/http + encoding/json，不新增第三方依赖）。
package worker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client 是 rsi-worker 进程访问控制面 worker 协议的 HTTP 客户端。
type Client struct {
	baseURL string
	token   string
	hc      *http.Client
}

// NewClient 创建 worker 客户端。baseURL 形如 http://127.0.0.1:8088（不含尾斜杠）。
func NewClient(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		hc:      &http.Client{Timeout: 30 * time.Second},
	}
}

// do 执行一次 JSON 请求：序列化 reqBody、注入共享 token、解析非 2xx 错误或 out 响应。
func (c *Client) do(method, path string, reqBody interface{}, out interface{}) error {
	var body io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("序列化请求失败: %w", err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.baseURL+path, body)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("X-Worker-Token", c.token)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if strings.TrimSpace(e.Error) == "" {
			e.Error = resp.Status
		}
		return fmt.Errorf("%s %s: %s", method, path, e.Error)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("解析响应失败: %w", err)
		}
	}
	return nil
}

// Register 幂等注册 worker。
func (c *Client) Register(req RegisterRequest) (*RegisterResponse, error) {
	var out RegisterResponse
	if err := c.do(http.MethodPost, "/api/v1/workers/register", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Heartbeat 发送心跳（可选携带资源刷新，服务端顺带续租活跃 lease）。
func (c *Client) Heartbeat(workerID string, res *Resources) (*HeartbeatResponse, error) {
	var out HeartbeatResponse
	req := HeartbeatRequest{Resources: res}
	if err := c.do(http.MethodPost, fmt.Sprintf("/api/v1/workers/%s/heartbeat", workerID), req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Claim 拉取一个可调度任务。队列为空时返回 assigned=false，协议不兼容的分配返回错误。
func (c *Client) Claim(workerID string) (*ClaimResponse, error) {
	var out ClaimResponse
	if err := c.do(http.MethodPost, fmt.Sprintf("/api/v1/workers/%s/claim", workerID), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReportResult 回传任务执行结果（含 lease 归属对账与幂等去重）。
func (c *Client) ReportResult(workerID string, rep ResultReport) (*ResultAck, error) {
	var out ResultAck
	if err := c.do(http.MethodPost, fmt.Sprintf("/api/v1/workers/%s/jobs/%s/result", workerID, rep.JobID), rep, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
