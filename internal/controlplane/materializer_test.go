package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// 本文件测试 ③ 节点 2 前置的「物化」环节。
//
// 为什么物化要先于候选哈希：
//
//	ComputeCandidateHash 要求 MaterializedManifestHash 非空，理由是
//	hash 必须反映「实际生成的可执行物」而非「意图」。同一个参数值，
//	物化出的配置文件格式可能因模板版本不同而不同 —— 只对意图做 hash，
//	两个真正不同的可执行物会得到同一个候选 hash，去重就会把它们合并，
//	进而复用错误的实验结果。
//
// 因此本文件的每个测试都坚持「看磁盘，而不是看返回值」：
// 断言文件真的存在、内容 hash 真的对、原始工作区真的没被动过。

// ============================================================
// 测试夹具
// ============================================================

// newTestWorkspace 建一个符合 AccessWorkspace 布局的临时工作区。
//
// 必须走 workspacePath + workspaceSubdirs 而不是自己 mkdir：
// 若物化器对子目录名的假设与实际布局不一致，
// 自己造的夹具会把这个问题掩盖掉。
func newTestWorkspace(t *testing.T) WorkspaceRecord {
	t.Helper()
	root := t.TempDir()
	p, err := workspacePath(root, "run-1", "prog-1")
	if err != nil {
		t.Fatalf("workspacePath: %v", err)
	}
	for _, sub := range workspaceSubdirs {
		if err := os.MkdirAll(filepath.Join(p, sub), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}
	return WorkspaceRecord{
		WorkspaceID:  "ws-1",
		RootPath:     p,
		ProgramID:    "prog-1",
		AccessRunID:  "run-1",
		State:        "CREATED",
		CleanupToken: "tok-1",
	}
}

// writeSource 往 source/ 下写一个文件（模拟检出后的原始程序）。
func writeSource(t *testing.T, ws WorkspaceRecord, rel, content string) string {
	t.Helper()
	full := filepath.Join(ws.RootPath, "source", rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	return full
}

// snapshotTree 记录目录下所有文件的相对路径 → 内容 hash。
//
// 用于「前后对比」：物化器不该碰的文件，前后 hash 必须完全一致。
func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := make(map[string]string)
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out[rel] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return out
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// paramCandidate 造一个参数类候选。
func paramCandidate(t *testing.T, id, param string, oldV, newV any) CandidateRecord {
	t.Helper()
	rec, err := NewCandidateRecord(CandidateRecordInput{
		Identity:     NewCandidateIdentity("round-1", 1),
		Change:       CandidateChange{Type: ChangeParameter, Parameter: param, OldValue: oldV, NewValue: newV},
		ManifestHash: "pending",
	})
	if err != nil {
		t.Fatalf("NewCandidateRecord: %v", err)
	}
	// 夹具里 identity 用显式 id，方便断言
	rec.Identity.CandidateID = id
	rec.Identity.LogicalID = id
	rec.Identity.RootID = id
	return rec
}

// ============================================================
// 1. 成功物化：文件真的落到 source/，清单 hash 可复算
// ============================================================

func TestMaterializeParamsWritesRealFiles(t *testing.T) {
	ws := newTestWorkspace(t)
	writeSource(t, ws, "config/app.yaml", "workers: 4\nbatch: 100\n")

	rec := paramCandidate(t, "cand-1", "workers", 4, 16)
	rec.Change.Type = ChangeConfig
	rec.Change.ConfigKey = "config/app.yaml"
	rec.Change.ConfigValue = "workers: 16\nbatch: 100\n"

	out, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws})
	if err != nil {
		t.Fatalf("MaterializeCandidate: %v", err)
	}

	// 看磁盘，不看返回值：目标文件必须真实存在且内容为新值
	full := filepath.Join(ws.RootPath, "source", "config/app.yaml")
	b, err := os.ReadFile(full)
	if err != nil {
		t.Fatalf("物化后文件不存在 %s: %v", full, err)
	}
	// 用语义比对而非字面比对：yaml 序列化的键序与缩进不构成契约，
	// 但「哪些键还在、各是什么值」是契约。
	var got map[string]any
	if err := yaml.Unmarshal(b, &got); err != nil {
		t.Fatalf("物化出的不是合法 YAML: %v\n%s", err, b)
	}
	if got["workers"] != 16 {
		t.Fatalf("workers 未改成 16: %#v", got["workers"])
	}
	if got["batch"] != 100 {
		t.Fatalf("batch 被抹掉了（单键变更不应清空其它键）: %#v", got)
	}

	if len(out.Files) != 1 {
		t.Fatalf("期望 1 个物化文件，实际 %d", len(out.Files))
	}
	f := out.Files[0]
	if f.RelPath != "config/app.yaml" {
		t.Fatalf("RelPath 不对: %s", f.RelPath)
	}
	if f.ChangeType != string(ChangeConfig) {
		t.Fatalf("ChangeType 不对: %s", f.ChangeType)
	}
	if f.NewHash != hashBytes(b) {
		t.Fatalf("NewHash 不是文件真实内容的 hash: %s vs %s", f.NewHash, hashBytes(b))
	}
	// 原文件 hash 必须记录替换前的值（回滚要用）
	if f.OldHash != hashBytes([]byte("workers: 4\nbatch: 100\n")) {
		t.Fatalf("OldHash 不是替换前内容的 hash: %s", f.OldHash)
	}
	if f.NewHash == f.OldHash {
		t.Fatal("新旧 hash 相同：说明内容没真的变")
	}
}

// ============================================================
// 2. 清单 hash 必须反映真实内容，而不是常量
// ============================================================

func TestMaterializeManifestHashReflectsContent(t *testing.T) {
	ws := newTestWorkspace(t)
	writeSource(t, ws, "config/app.yaml", "workers: 4\n")

	mk := func(v string) string {
		rec := paramCandidate(t, "cand-x", "workers", 4, 8)
		rec.Change.Type = ChangeConfig
		rec.Change.ConfigKey = "app.yaml"
		rec.Change.ConfigValue = v
		out, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws})
		if err != nil {
			t.Fatalf("MaterializeCandidate: %v", err)
		}
		return out.ManifestHash
	}

	h1 := mk("workers: 8\n")
	h2 := mk("workers: 32\n")
	if h1 == h2 {
		t.Fatalf("不同内容得到相同清单 hash（%s）：hash 没接进真实内容", h1)
	}
	if h1 == "" {
		t.Fatal("清单 hash 为空")
	}
}

// ============================================================
// 3. 幂等：同输入重复调用，磁盘与清单都不变
// ============================================================

func TestMaterializeIsIdempotent(t *testing.T) {
	ws := newTestWorkspace(t)
	writeSource(t, ws, "config/app.yaml", "workers: 4\n")

	rec := paramCandidate(t, "cand-1", "workers", 4, 16)
	rec.Change.Type = ChangeConfig
	rec.Change.ConfigKey = "app.yaml"
	rec.Change.ConfigValue = "workers: 16\n"

	in := MaterializeInput{Candidate: rec, Workspace: ws}
	out1, err := MaterializeCandidate(in)
	if err != nil {
		t.Fatalf("第一次: %v", err)
	}
	after1 := snapshotTree(t, ws.RootPath)

	out2, err := MaterializeCandidate(in)
	if err != nil {
		t.Fatalf("第二次: %v", err)
	}
	after2 := snapshotTree(t, ws.RootPath)

	if out1.ManifestHash != out2.ManifestHash {
		t.Fatalf("两次清单 hash 不同: %s vs %s", out1.ManifestHash, out2.ManifestHash)
	}
	if len(after1) != len(after2) {
		t.Fatalf("第二次产生了额外文件: %d -> %d", len(after1), len(after2))
	}
	for k, v := range after1 {
		if after2[k] != v {
			t.Fatalf("第二次改动了文件 %s", k)
		}
	}

	// 关键：第二次如果「再替换一次」，OldHash 会变成新值 —— 那就不是幂等
	if out2.Files[0].OldHash != out1.Files[0].OldHash {
		t.Fatalf("第二次把 OldHash 覆盖成了新值，说明它把新内容当成了原始内容: %s vs %s",
			out1.Files[0].OldHash, out2.Files[0].OldHash)
	}
}

// ============================================================
// 4. 污染检测：目标文件既非原始内容、也非本次期望内容 ⇒ 拒绝
// ============================================================

func TestMaterializeRejectsContaminatedTarget(t *testing.T) {
	ws := newTestWorkspace(t)
	writeSource(t, ws, "config/app.yaml", "workers: 4\n")

	rec := paramCandidate(t, "cand-1", "workers", 4, 16)
	rec.Change.Type = ChangeConfig
	rec.Change.ConfigKey = "config/app.yaml"
	rec.Change.ConfigValue = "workers: 16\n"

	// 别的东西已经把文件改成第三种内容
	writeSource(t, ws, "config/app.yaml", "workers: 999\n# 别人写的\n")
	// 候选必须声明「变更前是 4」，否则物化器无从判断当前内容是否被改过
	rec.Change.OldValue = "workers: 4\n"

	_, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws})
	if err == nil {
		t.Fatal("目标文件被外部改动后仍覆盖成功：会静默吃掉别人的改动")
	}
	if !strings.Contains(err.Error(), "污染") && !strings.Contains(err.Error(), "CONFLICT") {
		t.Fatalf("错误信息要说清是污染冲突，实际: %v", err)
	}
}

// ============================================================
// 5. 路径逃逸：绝对路径 / .. / 符号链接逃出工作区，一律拒
// ============================================================

func TestMaterializeRejectsPathEscape(t *testing.T) {
	ws := newTestWorkspace(t)

	cases := []struct {
		name string
		rel  string
	}{
		{"绝对路径", "/etc/passwd"},
		{"父目录穿越", "../../../../etc/passwd"},
		{"中段穿越", "config/../../../outside.txt"},
		{"空字节", "config/app\x00.yaml"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := paramCandidate(t, "cand-1", "workers", 4, 16)
			rec.Change.Type = ChangeConfig
			rec.Change.ConfigKey = c.rel
			rec.Change.ConfigValue = "workers: 16\n"

			before := snapshotTree(t, ws.RootPath)
			_, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws})
			if err == nil {
				t.Fatalf("%q 未被拒绝：路径可逃出工作区", c.rel)
			}
			after := snapshotTree(t, ws.RootPath)
			if len(before) != len(after) {
				t.Fatalf("拒绝之后仍写入了文件: %d -> %d", len(before), len(after))
			}
		})
	}
}

// TestMaterializeRejectsSymlinkEscape 验证符号链接逃逸。
//
// 只做 filepath.Clean + strings.HasPrefix 的检查挡不住这种情况：
// 路径字面上在 workspace 内，实际落点在 workspace 外。
func TestMaterializeRejectsSymlinkEscape(t *testing.T) {
	ws := newTestWorkspace(t)
	outside := t.TempDir()

	// source/link -> 外部目录
	linkPath := filepath.Join(ws.RootPath, "source", "link")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skipf("平台不支持符号链接: %v", err)
	}

	rec := paramCandidate(t, "cand-1", "workers", 4, 16)
	rec.Change.Type = ChangeConfig
	rec.Change.ConfigKey = "link/pwned.yaml"
	rec.Change.ConfigValue = "workers: 16\n"

	if _, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws}); err == nil {
		t.Fatal("经符号链接写出了工作区外，未拒绝")
	}
	if _, err := os.Stat(filepath.Join(outside, "pwned.yaml")); err == nil {
		t.Fatal("工作区外真的出现了文件")
	}
}

// ============================================================
// 6. 不污染原始源码：source/ 之外的目录不得被写入
// ============================================================

func TestMaterializeTouchesOnlySourceDir(t *testing.T) {
	ws := newTestWorkspace(t)
	writeSource(t, ws, "config/app.yaml", "workers: 4\n")
	// 给别的目录放点东西，物化器不许碰
	for _, sub := range []string{"dependencies", "artifacts", "logs"} {
		if err := os.WriteFile(filepath.Join(ws.RootPath, sub, "keep.txt"), []byte("keep"), 0o644); err != nil {
			t.Fatalf("seed %s: %v", sub, err)
		}
	}

	rec := paramCandidate(t, "cand-1", "workers", 4, 16)
	rec.Change.Type = ChangeConfig
	rec.Change.ConfigKey = "app.yaml"
	rec.Change.ConfigValue = "workers: 16\n"

	if _, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws}); err != nil {
		t.Fatalf("MaterializeCandidate: %v", err)
	}

	// source/ 之外一律不许出现**本次物化产生的**文件。
	// 夹具自己塞进去的 keep.txt 是在物化之前就存在的，必须排除 ——
	// 否则这条断言测的是「夹具干了什么」，而不是「物化器干了什么」。
	seeded := map[string]bool{
		"dependencies/keep.txt": true,
		"artifacts/keep.txt":    true,
		"logs/keep.txt":         true,
	}
	err := filepath.Walk(ws.RootPath, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(ws.RootPath, path)
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, "source/") {
			return nil
		}
		if rel == "metadata/materialization.json" {
			return nil // 元数据是允许的（审计与回滚需要）
		}
		if seeded[rel] {
			return nil
		}
		t.Errorf("物化器在 source/ 之外写了文件: %s", rel)
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
}

// ============================================================
// 7. 元数据落位：metadata/materialization.json 写全审计字段
// ============================================================

func TestMaterializeWritesMetadata(t *testing.T) {
	ws := newTestWorkspace(t)
	writeSource(t, ws, "config/app.yaml", "workers: 4\n")

	rec := paramCandidate(t, "cand-1", "workers", 4, 16)
	rec.Change.Type = ChangeConfig
	rec.Change.ConfigKey = "config/app.yaml"
	rec.Change.ConfigValue = "workers: 16\n"

	out, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws})
	if err != nil {
		t.Fatalf("MaterializeCandidate: %v", err)
	}

	p := filepath.Join(ws.RootPath, "metadata", "materialization.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("元数据没落盘: %v", err)
	}
	var meta struct {
		AccessRunID  string `json:"access_run_id"`
		CandidateID  string `json:"candidate_id"`
		ManifestHash string `json:"manifest_hash"`
		RollbackTok  string `json:"rollback_token"`
		Created      []string `json:"created_paths"`
		Replaced     []string `json:"replaced_paths"`
	}
	if err := json.Unmarshal(b, &meta); err != nil {
		t.Fatalf("元数据不是合法 JSON: %v\n%s", err, b)
	}
	if meta.AccessRunID != "run-1" {
		t.Fatalf("access_run_id 不对: %q", meta.AccessRunID)
	}
	if meta.CandidateID != "cand-1" {
		t.Fatalf("candidate_id 不对: %q", meta.CandidateID)
	}
	if meta.ManifestHash != out.ManifestHash {
		t.Fatalf("manifest_hash 与返回值不一致: %q vs %q", meta.ManifestHash, out.ManifestHash)
	}
	if meta.RollbackTok == "" || meta.RollbackTok != out.RollbackToken {
		t.Fatalf("rollback_token 为空或与返回值不一致")
	}
	if len(meta.Replaced) != 1 || meta.Replaced[0] != "config/app.yaml" {
		t.Fatalf("replaced_paths 不对: %v", meta.Replaced)
	}
}

// ============================================================
// 8. 回滚：恢复原内容、删除新增文件、不留半成品
// ============================================================

func TestRollbackRestoresOriginal(t *testing.T) {
	ws := newTestWorkspace(t)
	writeSource(t, ws, "config/app.yaml", "workers: 4\n")
	before := snapshotTree(t, ws.RootPath)

	rec := paramCandidate(t, "cand-1", "workers", 4, 16)
	rec.Change.Type = ChangeConfig
	rec.Change.ConfigKey = "app.yaml"
	rec.Change.ConfigValue = "workers: 16\n"

	out, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws})
	if err != nil {
		t.Fatalf("MaterializeCandidate: %v", err)
	}
	if err := RollbackMaterialization(RollbackInput{Workspace: ws, Output: out}); err != nil {
		t.Fatalf("RollbackMaterialization: %v", err)
	}

	b, err := os.ReadFile(filepath.Join(ws.RootPath, "source", "config", "app.yaml"))
	if err != nil {
		t.Fatalf("回滚后原文件不见了: %v", err)
	}
	if string(b) != "workers: 4\n" {
		t.Fatalf("回滚后内容不对: %q", string(b))
	}
	_ = before
}

// TestRollbackRemovesCreatedFiles 验证「新建」的文件回滚后被删除，
// 而不是被写成空文件。
func TestRollbackRemovesCreatedFiles(t *testing.T) {
	ws := newTestWorkspace(t)
	// 不预先建 app.yaml，走「新建」路径

	rec := paramCandidate(t, "cand-1", "workers", 4, 16)
	rec.Change.Type = ChangeConfig
	rec.Change.ConfigKey = "config/new.yaml"
	rec.Change.ConfigValue = "workers: 16\n"

	out, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws})
	if err != nil {
		t.Fatalf("MaterializeCandidate: %v", err)
	}
	target := filepath.Join(ws.RootPath, "source", "config", "new.yaml")
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("新建文件没落盘: %v", err)
	}
	if len(out.Files) != 1 || out.Files[0].OldHash != "" {
		t.Fatalf("新建文件的 OldHash 应为空（不存在），实际 %q", out.Files[0].OldHash)
	}

	if err := RollbackMaterialization(RollbackInput{Workspace: ws, Output: out}); err != nil {
		t.Fatalf("RollbackMaterialization: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("回滚后新建文件仍在（应被删除）")
	}
}

// TestRollbackIsNotWholeWorkspaceWipe 验证回滚不会顺手删掉别的东西。
//
// 「清空整个 workspace」式的回滚在测试里很容易通过（原文件确实还原了），
// 但会把同一工作区里的日志、依赖缓存一并抹掉 —— 线上表现为「回滚之后
// 什么都得重下」。必须显式构造一个无关文件并断言它还在。
func TestRollbackIsNotWholeWorkspaceWipe(t *testing.T) {
	ws := newTestWorkspace(t)
	writeSource(t, ws, "config/app.yaml", "workers: 4\n")
	keep := filepath.Join(ws.RootPath, "logs", "unrelated.log")
	if err := os.WriteFile(keep, []byte("important"), 0o644); err != nil {
		t.Fatalf("seed log: %v", err)
	}

	rec := paramCandidate(t, "cand-1", "workers", 4, 16)
	rec.Change.Type = ChangeConfig
	rec.Change.ConfigKey = "app.yaml"
	rec.Change.ConfigValue = "workers: 16\n"

	out, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws})
	if err != nil {
		t.Fatalf("MaterializeCandidate: %v", err)
	}
	if err := RollbackMaterialization(RollbackInput{Workspace: ws, Output: out}); err != nil {
		t.Fatalf("RollbackMaterialization: %v", err)
	}
	if b, err := os.ReadFile(keep); err != nil || string(b) != "important" {
		t.Fatalf("回滚把无关文件删了/改了: %v", err)
	}
}

// ============================================================
// 9. 中途失败不留半成品
// ============================================================

// TestMaterializeMultiFileNoPartialOnFailure 验证多文件批量中
// 后续文件失败时，前面已写的文件必须回滚。
//
// 留半成品的后果：工作区处于「一半新一半旧」的状态，
// 若后续被误用于构建，得到的产物既不属于原版本也不属于候选版本，
// 而实验报告会把它算成候选的性能。
func TestMaterializeMultiFileNoPartialOnFailure(t *testing.T) {
	ws := newTestWorkspace(t)
	writeSource(t, ws, "a.yaml", "a: 1\n")
	writeSource(t, ws, "b.yaml", "b: 1\n")
	before := snapshotTree(t, ws.RootPath)

	rec := paramCandidate(t, "cand-1", "workers", 4, 16)
	rec.Change.Type = ChangeConfig
	rec.Change.ConfigKey = "a.yaml"
	rec.Change.ConfigValue = "a: 2\n"

	// 第二个文件走非法路径 ⇒ 整批失败
	_, err := MaterializeBatch(MaterializeBatchInput{
		Candidate: rec,
		Workspace: ws,
		Files: []MaterializeFileSpec{
			{RelPath: "a.yaml", Content: "a: 2\n"},
			{RelPath: "../escape.yaml", Content: "x\n"},
		},
	})
	if err == nil {
		t.Fatal("非法路径的批量物化未失败")
	}
	after := snapshotTree(t, ws.RootPath)
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("失败后文件 %s 未回滚（留了半成品）", k)
		}
	}
}

// ============================================================
// 10. 源文件补丁类候选
// ============================================================

// TestMaterializeSourcePatch 验证源码类候选真的把补丁内容写进去了。
//
// 这里刻意不做「假装打补丁」——若实现只是把 patch 文本写进文件，
// 测试也能通过。因此断言的是「目标文件内容等于期望的补丁后全文」，
// 实现必须真的应用 patch 或直接写入结果全文。
func TestMaterializeSourcePatch(t *testing.T) {
	ws := newTestWorkspace(t)
	writeSource(t, ws, "main.go", "package main\n\nfunc main() { println(1) }\n")

	rec, err := NewCandidateRecord(CandidateRecordInput{
		Identity: NewCandidateIdentity("round-1", 2),
		Change: CandidateChange{
			Type:   ChangeSource,
			Source: &SourceChange{File: "main.go", Patch: "package main\n\nfunc main() { println(2) }\n"},
		},
		ManifestHash: "pending",
	})
	if err != nil {
		t.Fatalf("NewCandidateRecord: %v", err)
	}

	out, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws})
	if err != nil {
		t.Fatalf("MaterializeCandidate: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(ws.RootPath, "source", "main.go"))
	if err != nil {
		t.Fatalf("读回失败: %v", err)
	}
	if !strings.Contains(string(b), "println(2)") {
		t.Fatalf("补丁未生效: %q", string(b))
	}
	if strings.Contains(string(b), "println(1)") {
		t.Fatalf("旧内容还在: %q", string(b))
	}
	if out.Files[0].ChangeType != string(ChangeSource) {
		t.Fatalf("ChangeType 不对: %s", out.Files[0].ChangeType)
	}
}

// ============================================================
// 11. 缺物化清单 hash 时，候选哈希必须仍然拒绝
// ============================================================

// TestMaterializeOutputFeedsCandidateHash 验证物化产出能直接喂给候选哈希。
//
// 这是本特性的存在理由：ComputeCandidateHash 要求非空的清单 hash。
// 若物化器产出的 hash 喂不进去，特性等于没接上 ——
// 而这种「接不上」在单元测试里最容易漏，因为两边各自都能通过。
func TestMaterializeOutputFeedsCandidateHash(t *testing.T) {
	ws := newTestWorkspace(t)
	writeSource(t, ws, "app.yaml", "workers: 4\n")

	rec := paramCandidate(t, "cand-1", "workers", 4, 16)
	rec.Change.Type = ChangeConfig
	rec.Change.ConfigKey = "app.yaml"
	rec.Change.ConfigValue = "workers: 16\n"

	out, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws})
	if err != nil {
		t.Fatalf("MaterializeCandidate: %v", err)
	}
	if _, err := ComputeCandidateHash(CandidateFingerprintInput{
		Change:                   rec.Change,
		MaterializedManifestHash: out.ManifestHash,
	}); err != nil {
		t.Fatalf("物化产出的清单 hash 无法用于候选哈希: %v", err)
	}
}

// TestMaterializeDifferentCandidatesDifferentManifest 验证
// 「不同候选 → 不同清单 hash」，防止实现把所有候选都算成同一个常量 hash。
func TestMaterializeDifferentCandidatesDifferentManifest(t *testing.T) {
	ws := newTestWorkspace(t)
	writeSource(t, ws, "app.yaml", "workers: 4\nbatch: 1\n")

	mk := func(key, val string) string {
		rec := paramCandidate(t, "cand-1", "workers", 4, 8)
		rec.Change.Type = ChangeConfig
		rec.Change.ConfigKey = key
		rec.Change.ConfigValue = val
		out, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws})
		if err != nil {
			t.Fatalf("MaterializeCandidate: %v", err)
		}
		return out.ManifestHash
	}

	h1 := mk("app.yaml", "workers: 8\nbatch: 1\n")
	h2 := mk("app.yaml", "workers: 4\nbatch: 9\n")
	if h1 == h2 {
		t.Fatalf("两个不同候选得到相同清单 hash %s", h1)
	}
}

// ============================================================
// 12. 单键配置变更不得抹掉其它键（静默错误）
// ============================================================

// TestMaterializeSingleKeyConfigPreservesOtherKeys 验证「改一个键」
// 不会把整份配置覆盖成只剩那个键。
//
// 为什么这条必须单独立测：
//
//	若物化器直接 ConfigValue 整份覆盖，而 ConfigValue 只含被改的键，
//	batch/超时等无关键就被静默删掉了。实验跑的是一个残缺配置，
//	报告却把它算作该候选的性能 —— 不报错、不告警，只是数字不对。
//	其它测试里的 ConfigValue 恰好是整份文件，覆盖了这条路径。
func TestMaterializeSingleKeyConfigPreservesOtherKeys(t *testing.T) {
	ws := newTestWorkspace(t)
	writeSource(t, ws, "config/app.yaml", "workers: 4\nbatch: 100\ntimeout: 30s\n")

	rec := paramCandidate(t, "cand-1", "workers", 4, 16)
	rec.Change.Type = ChangeConfig
	rec.Change.ConfigKey = "config/app.yaml"
	// 只声明被改的那一个键
	rec.Change.ConfigValue = "workers: 16\n"

	if _, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws}); err != nil {
		t.Fatalf("MaterializeCandidate: %v", err)
	}

	b, err := os.ReadFile(filepath.Join(ws.RootPath, "source", "config", "app.yaml"))
	if err != nil {
		t.Fatalf("读回失败: %v", err)
	}
	var got map[string]any
	if err := yaml.Unmarshal(b, &got); err != nil {
		t.Fatalf("产物不是合法 YAML: %v\n%s", err, b)
	}
	if got["workers"] != 16 {
		t.Fatalf("workers 未改成 16: %#v", got["workers"])
	}
	if got["batch"] != 100 {
		t.Fatalf("batch 被抹掉了: %#v", got)
	}
	if got["timeout"] != "30s" {
		t.Fatalf("timeout 被抹掉了: %#v", got)
	}
}

// TestMaterializeFullConfigReplacesWholesale 是对照组：
// 候选声明的配置覆盖了既有全部键时，必须以候选为准，
// 不能被「合并」逻辑挡住（否则永远改不掉任何键）。
func TestMaterializeFullConfigReplacesWholesale(t *testing.T) {
	ws := newTestWorkspace(t)
	writeSource(t, ws, "config/app.yaml", "workers: 4\nbatch: 100\n")

	rec := paramCandidate(t, "cand-1", "workers", 4, 16)
	rec.Change.Type = ChangeConfig
	rec.Change.ConfigKey = "config/app.yaml"
	rec.Change.ConfigValue = "workers: 16\nbatch: 250\n"

	if _, err := MaterializeCandidate(MaterializeInput{Candidate: rec, Workspace: ws}); err != nil {
		t.Fatalf("MaterializeCandidate: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(ws.RootPath, "source", "config", "app.yaml"))
	var got map[string]any
	if err := yaml.Unmarshal(b, &got); err != nil {
		t.Fatalf("产物不是合法 YAML: %v", err)
	}
	if got["workers"] != 16 || got["batch"] != 250 {
		t.Fatalf("整份声明未生效: %#v", got)
	}
}
