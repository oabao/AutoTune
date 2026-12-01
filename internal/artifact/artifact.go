// Package artifact 实现 Artifact Manager（D04 §17）。
//
// 保存程序版本、配置、补丁、构建产物、日志、Profile 与 Benchmark 结果，
// 并以 sha256 哈希保证完整性、以文件 URI 落盘。
package artifact

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"rsi-platform/internal/store"
)

// ArtifactType 是 Artifact 类型（D04 §17.1）。
type ArtifactType string

const (
	ArtifactSource      ArtifactType = "SOURCE"
	ArtifactBinary      ArtifactType = "BINARY"
	ArtifactBuildLog    ArtifactType = "BUILD_LOG"
	ArtifactTestReport  ArtifactType = "TEST_REPORT"
	ArtifactProfile     ArtifactType = "PROFILE"
	ArtifactMetrics     ArtifactType = "METRICS"
	ArtifactBenchmark   ArtifactType = "BENCHMARK"
	ArtifactEnvironment ArtifactType = "ENVIRONMENT"
	ArtifactReplay      ArtifactType = "REPLAY_ARTIFACT"
)

// Artifact 是实验产物元数据（D04 §17.2）。
type Artifact struct {
	ID           string       `json:"artifact_id"`
	ExperimentID string       `json:"experiment_id"`
	CandidateID  string       `json:"candidate_id"`
	Type         ArtifactType `json:"type"`
	Hash         string       `json:"hash"`
	Size         int64        `json:"size"`
	ContentType  string       `json:"content_type"`
	StorageURI   string       `json:"storage_uri"`
	CreatedAt    time.Time    `json:"created_at"`
}

// ErrArtifactNotFound 表示 Artifact 不存在。
var ErrArtifactNotFound = errors.New("artifact not found")

// Manager 管理 Artifact 的存储与元数据。
type Manager struct {
	rootDir   string
	mu        sync.RWMutex
	artifacts map[string]*Artifact
	repo      *store.Repository // 可为 nil（纯内存索引态）
}

// NewManager 创建以 rootDir 为存储根的 Artifact Manager。repo 可选（nil 时纯内存索引）。
func NewManager(rootDir string, repo ...*store.Repository) *Manager {
	m := &Manager{
		rootDir:   rootDir,
		artifacts: make(map[string]*Artifact),
	}
	if len(repo) > 0 {
		m.repo = repo[0]
	}
	return m
}

// Save 保存数据并返回 Artifact 元数据（D04 §17.2：记录 hash/size/URI）。
func (m *Manager) Save(experimentID, candidateID string, typ ArtifactType, data []byte) (*Artifact, error) {
	id := newID("art-")
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])

	dir := filepath.Join(m.rootDir, experimentID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	uri := filepath.Join(dir, id)
	if err := os.WriteFile(uri, data, 0o644); err != nil {
		return nil, err
	}

	art := &Artifact{
		ID:           id,
		ExperimentID: experimentID,
		CandidateID:  candidateID,
		Type:         typ,
		Hash:         hash,
		Size:         int64(len(data)),
		StorageURI:   uri,
		CreatedAt:    time.Now(),
	}
	// 严格写穿：写文件 → 写 DB 行 → 写内存索引；DB 失败回删已写文件（best-effort 补偿）。
	if m.repo != nil {
		if err := m.repo.CreateArtifactRecord(artifactToModel(art)); err != nil {
			_ = os.Remove(uri)
			return nil, err
		}
	}
	m.mu.Lock()
	m.artifacts[id] = art
	m.mu.Unlock()
	return art, nil
}

// Get 返回 Artifact 元数据。
func (m *Manager) Get(artifactID string) (*Artifact, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	art, ok := m.artifacts[artifactID]
	if !ok {
		return nil, ErrArtifactNotFound
	}
	return art, nil
}

// List 返回全部 Artifact（按创建时间倒序，最新在前）。
func (m *Manager) List() []*Artifact {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*Artifact, 0, len(m.artifacts))
	for _, a := range m.artifacts {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

// ListByExperiment 返回实验的所有 Artifact（按 ID 排序）。
func (m *Manager) ListByExperiment(experimentID string) []*Artifact {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var ids []string
	for id, a := range m.artifacts {
		if a.ExperimentID == experimentID {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	out := make([]*Artifact, 0, len(ids))
	for _, id := range ids {
		out = append(out, m.artifacts[id])
	}
	return out
}

// ListByCandidate 返回某候选指定类型的 Artifact（按创建时间倒序，最新在前）。
//
// 用于「最终方案」导出：按候选 ID 定位 SOURCE 类型的源码 patch（D04 §17.1）。
// typ 为空串时返回该候选的全部类型。
func (m *Manager) ListByCandidate(candidateID string, typ ArtifactType) []*Artifact {
	m.mu.RLock()
	out := make([]*Artifact, 0, 4)
	for _, a := range m.artifacts {
		if a.CandidateID != candidateID {
			continue
		}
		if typ != "" && a.Type != typ {
			continue
		}
		out = append(out, a)
	}
	m.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID // 同刻创建时按 ID 倒序，保证确定性
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

// Read 从存储读回 Artifact 内容。
func (m *Manager) Read(artifactID string) ([]byte, error) {
	m.mu.RLock()
	art, ok := m.artifacts[artifactID]
	m.mu.RUnlock()
	if !ok {
		return nil, ErrArtifactNotFound
	}
	return os.ReadFile(art.StorageURI)
}

func newID(prefix string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}
