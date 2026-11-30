package artifact

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

// TestArtifactModelRoundTrip 验证领域 Artifact ↔ model.ArtifactRecord 转换无损。
func TestArtifactModelRoundTrip(t *testing.T) {
	a := &Artifact{
		ID:           "art-1",
		ExperimentID: "exp-1",
		CandidateID:  "cand-1",
		Type:         ArtifactBenchmark,
		Hash:         "abc123",
		Size:         42,
		ContentType:  "application/octet-stream",
		StorageURI:   "/tmp/art-1",
		CreatedAt:    time.Now(),
	}
	row := artifactToModel(a)
	got := artifactFromModel(*row)

	if got.ID != a.ID || got.ExperimentID != a.ExperimentID || got.CandidateID != a.CandidateID {
		t.Errorf("标量字段往返不一致: %+v", got)
	}
	if got.Type != a.Type || got.Hash != a.Hash || got.Size != a.Size {
		t.Errorf("类型/hash/size 往返不一致: %+v", got)
	}
	if got.StorageURI != a.StorageURI || got.ContentType != a.ContentType {
		t.Errorf("URI/content_type 往返不一致: %+v", got)
	}
}

// TestArtifactHydrateNilRepo 验证 repo==nil 时 Hydrate 直接返回。
func TestArtifactHydrateNilRepo(t *testing.T) {
	m := NewManager(t.TempDir())
	if err := m.Hydrate(); err != nil {
		t.Fatalf("nil repo Hydrate 应返回 nil，实际 %v", err)
	}
}

// TestArtifactSaveWriteThroughAndHydrate 验证 Save 写穿 + 重启 Hydrate 重建索引。
func TestArtifactSaveWriteThroughAndHydrate(t *testing.T) {
	db, err := store.Open(store.TestDSNDomain)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	// 只迁移/清空本包关心的表，避免与 knowledge/worker 包并行时互相 TRUNCATE。
	if err := db.AutoMigrate(&model.ArtifactRecord{}); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := db.Exec("TRUNCATE TABLE artifact_index").Error; err != nil {
		t.Fatalf("TRUNCATE artifact_index 失败: %v", err)
	}
	repo := store.NewRepository(db)
	root := t.TempDir()

	m := NewManager(root, repo)
	data := []byte("benchmark raw data")
	art, err := m.Save("exp-1", "cand-1", ArtifactBenchmark, data)
	if err != nil {
		t.Fatalf("Save 失败: %v", err)
	}

	// DB 中应存在对应行。
	rows, err := repo.ListArtifactRecords()
	if err != nil {
		t.Fatalf("ListArtifactRecords 失败: %v", err)
	}
	if len(rows) != 1 || rows[0].Hash != art.Hash || rows[0].Size != int64(len(data)) || rows[0].StorageURI != art.StorageURI {
		t.Errorf("产物索引落库错误: %+v", rows)
	}

	// 模拟重启：新建实例 Hydrate，List/Get/Read 可用。
	m2 := NewManager(root, repo)
	if err := m2.Hydrate(); err != nil {
		t.Fatalf("Hydrate 失败: %v", err)
	}
	got, err := m2.Get(art.ID)
	if err != nil || got.Hash != art.Hash {
		t.Errorf("Hydrate 后 Get 失败: %v %+v", err, got)
	}
	back, err := m2.Read(art.ID)
	if err != nil || string(back) != string(data) {
		t.Errorf("Hydrate 后 Read 失败: %v", err)
	}
	if len(m2.List()) != 1 {
		t.Errorf("Hydrate 后 List 应返回 1 条，实际 %d", len(m2.List()))
	}
}

// TestArtifactSaveDBFailureRemovesFile 验证 DB 失败时回删已写文件且内存不新增。
func TestArtifactSaveDBFailureRemovesFile(t *testing.T) {
	db, err := store.Open(store.TestDSNDomain)
	if err != nil {
		t.Skipf("PostgreSQL 未就绪，跳过: %v", err)
	}
	sqlDB, _ := db.DB()
	_ = sqlDB.Close()
	repo := store.NewRepository(db)
	root := t.TempDir()

	m := NewManager(root, repo)
	_, err = m.Save("exp-1", "cand-1", ArtifactBenchmark, []byte("data"))
	if err == nil {
		t.Fatalf("DB 已关闭，Save 应失败")
	}
	if len(m.List()) != 0 {
		t.Errorf("DB 失败后内存索引不应新增，实际 %d 条", len(m.List()))
	}
	// 文件应被补偿回删：exp-1 目录为空或不存在。
	entries, _ := os.ReadDir(filepath.Join(root, "exp-1"))
	if len(entries) != 0 {
		t.Errorf("DB 失败后文件应回删，实际残留 %d 个文件", len(entries))
	}
}

// TestArtifactGetNotFoundNilRepo 回归：nil repo 行为不变。
func TestArtifactGetNotFoundNilRepo(t *testing.T) {
	m := NewManager(t.TempDir())
	if _, err := m.Get("nope"); !errors.Is(err, ErrArtifactNotFound) {
		t.Errorf("未找到应返回 ErrArtifactNotFound，实际: %v", err)
	}
}
