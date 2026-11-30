package remote

import (
	"os"
	"strings"
	"testing"
)

func TestLoadArtifactHappyPath(t *testing.T) {
	dir := t.TempDir()
	artifact := dir + "/p.tar.gz"
	writeTarGz(t, artifact, map[string]tarFile{
		"manifest.json": {data: []byte(`{
			"adapter_id": "demo",
			"type": "generic",
			"version": "1.0.0",
			"sdk_version": "1.0",
			"capabilities": ["program_discovery"],
			"runtime_requirements": {"supported_os": ["linux","darwin"], "supported_architectures": ["amd64","arm64"]},
			"permission_manifest": {"allowed_operations": ["discover"]},
			"entrypoint": "bin/plugin",
			"checksum": ""
		}`)},
		"bin/plugin": {data: []byte("#!/bin/sh\nexec python3 plugin.py\n"), mode: 0o755},
	})
	em, sha, err := LoadArtifact(artifact, dir+"/dest")
	if err != nil {
		t.Fatalf("LoadArtifact 失败: %v", err)
	}
	if em.AdapterID != "demo" || em.Entrypoint != "bin/plugin" {
		t.Fatalf("manifest 解析错误: %+v", em)
	}
	if sha == "" {
		t.Fatal("sha256 不应为空")
	}
	if em.ToAdapterManifest().PermissionManifest == nil {
		t.Fatal("PermissionManifest 应为非 nil（外部判别位）")
	}
}

func TestLoadArtifactMissingManifest(t *testing.T) {
	dir := t.TempDir()
	artifact := dir + "/p.tar.gz"
	writeTarGz(t, artifact, map[string]tarFile{
		"plugin": {data: []byte("x"), mode: 0o755},
	})
	if _, _, err := LoadArtifact(artifact, dir+"/dest"); err == nil || !strings.Contains(err.Error(), "manifest.json") {
		t.Fatalf("缺失 manifest.json 应报错，实际 %v", err)
	}
}

func TestLoadArtifactSHA256Mismatch(t *testing.T) {
	dir := t.TempDir()
	artifact := dir + "/p.tar.gz"
	writeTarGz(t, artifact, map[string]tarFile{
		"manifest.json": {data: []byte(`{
			"adapter_id": "demo", "type": "generic", "version": "1.0.0", "sdk_version": "1.0",
			"capabilities": ["program_discovery"], "entrypoint": "plugin", "checksum": "deadbeef"
		}`)},
		"plugin": {data: []byte("x"), mode: 0o755},
	})
	if _, _, err := LoadArtifact(artifact, dir+"/dest"); err == nil || !strings.Contains(err.Error(), "SHA256 不符") {
		t.Fatalf("SHA256 不符应报错，实际 %v", err)
	}
}

func TestLoadArtifactEntrypointNotExecutable(t *testing.T) {
	dir := t.TempDir()
	artifact := dir + "/p.tar.gz"
	writeTarGz(t, artifact, map[string]tarFile{
		"manifest.json": {data: []byte(`{
			"adapter_id": "demo", "type": "generic", "version": "1.0.0", "sdk_version": "1.0",
			"capabilities": ["program_discovery"], "entrypoint": "plugin"
		}`)},
		"plugin": {data: []byte("x"), mode: 0o644}, // 不可执行
	})
	if _, _, err := LoadArtifact(artifact, dir+"/dest"); err == nil || !strings.Contains(err.Error(), "不可执行") {
		t.Fatalf("entrypoint 不可执行应报错，实际 %v", err)
	}
}

func TestLoadArtifactPathTraversalRejected(t *testing.T) {
	dir := t.TempDir()
	artifact := dir + "/p.tar.gz"
	writeTarGz(t, artifact, map[string]tarFile{
		"../evil": {data: []byte("x")},
	})
	if _, _, err := LoadArtifact(artifact, dir+"/dest"); err == nil || !strings.Contains(err.Error(), "越界") {
		t.Fatalf("路径穿越应报错，实际 %v", err)
	}
}

func TestLoadArtifactTooLarge(t *testing.T) {
	dir := t.TempDir()
	artifact := dir + "/big.tar.gz"
	// 直接写一个超过 MaxArtifactSizeBytes 的文件（不要求是合法 tar.gz，大小校验先于解析）。
	if err := os.WriteFile(artifact, make([]byte, MaxArtifactSizeBytes+1), 0o644); err != nil {
		t.Fatalf("写超大制品失败: %v", err)
	}
	if _, _, err := LoadArtifact(artifact, dir+"/dest"); err == nil || !strings.Contains(err.Error(), "大小上限") {
		t.Fatalf("超大制品应被拒绝，实际 %v", err)
	}
}

func TestLoadArtifactStrictUnknownKey(t *testing.T) {
	dir := t.TempDir()
	artifact := dir + "/p.tar.gz"
	writeTarGz(t, artifact, map[string]tarFile{
		"manifest.json": {data: []byte(`{
			"adapter_id": "demo", "type": "generic", "version": "1.0.0", "sdk_version": "1.0",
			"capabilities": ["program_discovery"], "entrypoint": "plugin", "unknown_field": true
		}`)},
		"plugin": {data: []byte("x"), mode: 0o755},
	})
	if _, _, err := LoadArtifact(artifact, dir+"/dest"); err == nil || !strings.Contains(err.Error(), "manifest.json 解析失败") {
		t.Fatalf("未知 key 应被 strict schema 拒绝，实际 %v", err)
	}
}
