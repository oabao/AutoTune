package artifact

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"testing"
)

func TestSaveAndRead(t *testing.T) {
	m := NewManager(t.TempDir())
	data := []byte("benchmark raw data")
	art, err := m.Save("exp-1", "cand-1", ArtifactBenchmark, data)
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	if art.Size != int64(len(data)) {
		t.Errorf("size 错误: %d", art.Size)
	}
	got, err := m.Get(art.ID)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if got.Type != ArtifactBenchmark || got.ExperimentID != "exp-1" {
		t.Errorf("metadata 错误: %+v", got)
	}
	back, err := m.Read(art.ID)
	if err != nil {
		t.Fatalf("读回失败: %v", err)
	}
	if string(back) != string(data) {
		t.Errorf("读回内容不一致")
	}
}

func TestSaveComputesHash(t *testing.T) {
	m := NewManager(t.TempDir())
	data := []byte("hello")
	art, _ := m.Save("exp-1", "cand-1", ArtifactSource, data)
	h := sha256.Sum256(data)
	want := hex.EncodeToString(h[:])
	if art.Hash != want {
		t.Errorf("hash 错误: got %s want %s", art.Hash, want)
	}
}

func TestListByExperiment(t *testing.T) {
	m := NewManager(t.TempDir())
	_, _ = m.Save("exp-1", "cand-1", ArtifactBuildLog, []byte("a"))
	_, _ = m.Save("exp-1", "cand-1", ArtifactProfile, []byte("b"))
	_, _ = m.Save("exp-2", "cand-1", ArtifactMetrics, []byte("c"))

	list := m.ListByExperiment("exp-1")
	if len(list) != 2 {
		t.Errorf("exp-1 应有 2 个 artifact，实际 %d", len(list))
	}
}

func TestList(t *testing.T) {
	m := NewManager(t.TempDir())
	_, _ = m.Save("exp-1", "cand-1", ArtifactMetrics, []byte("a"))
	_, _ = m.Save("exp-1", "cand-2", ArtifactMetrics, []byte("b"))
	_, _ = m.Save("exp-2", "cand-1", ArtifactBenchmark, []byte("c"))

	list := m.List()
	if len(list) != 3 {
		t.Errorf("List 应返回 3 个 artifact，实际 %d", len(list))
	}
}

// TestListByCandidate 验证按候选 ID + 类型过滤（最终方案导出定位源码 patch）。
func TestListByCandidate(t *testing.T) {
	m := NewManager(t.TempDir())
	_, _ = m.Save("source-cand-1", "cand-1", ArtifactSource, []byte("diff v1"))
	_, _ = m.Save("source-cand-1", "cand-1", ArtifactBuildLog, []byte("log"))
	_, _ = m.Save("exp-x", "cand-2", ArtifactSource, []byte("other"))

	all := m.ListByCandidate("cand-1", "")
	if len(all) != 2 {
		t.Fatalf("cand-1 应有 2 个 artifact，实际 %d", len(all))
	}
	src := m.ListByCandidate("cand-1", ArtifactSource)
	if len(src) != 1 {
		t.Fatalf("cand-1 的 SOURCE 应有 1 个，实际 %d", len(src))
	}
	if data, err := m.Read(src[0].ID); err != nil || string(data) != "diff v1" {
		t.Errorf("SOURCE 内容错误: %q / %v", string(data), err)
	}
	if len(m.ListByCandidate("missing", ArtifactSource)) != 0 {
		t.Error("未知候选应返回空集合")
	}
}

func TestArtifactFileOnDisk(t *testing.T) {
	root := t.TempDir()
	m := NewManager(root)
	data := []byte("payload")
	art, _ := m.Save("exp-1", "cand-1", ArtifactBenchmark, data)
	// StorageURI 应指向 rootDir 下的真实文件。
	if !filepath.HasPrefix(art.StorageURI, root) {
		t.Errorf("StorageURI 应在 rootDir 下: %s", art.StorageURI)
	}
}

func TestGetNotFound(t *testing.T) {
	m := NewManager(t.TempDir())
	if _, err := m.Get("nope"); !errors.Is(err, ErrArtifactNotFound) {
		t.Errorf("未找到应返回 ErrArtifactNotFound，实际: %v", err)
	}
}
