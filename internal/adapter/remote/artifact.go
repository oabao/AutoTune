package remote

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// MaxArtifactSizeBytes 是外部插件 tar.gz 制品的最大允许大小（16MiB）。
// 上传与加载两处都按此上限拒绝超大制品，防 tar.gz 炸弹 / 整包读入的 DoS。
const MaxArtifactSizeBytes = 16 << 20 // 16 MiB

// LoadArtifact 解压 tar.gz 制品到 destDir，并返回 (ExternalManifest, sha256, error)。
//
// 校验顺序：读文件（大小上限 + 计算 SHA256）→ 解压（防路径穿越）→ strict 解析 manifest.json →
// 校验 entrypoint 存在且可执行 → SHA256 匹配（若 manifest.checksum 声明）。
// 解压前会清空 destDir，保证幂等重解压。
func LoadArtifact(artifactURI, destDir string) (*ExternalManifest, string, error) {
	if artifactURI == "" {
		return nil, "", errors.New("artifact_uri 不能为空")
	}
	if strings.HasPrefix(artifactURI, "oci://") {
		return nil, "", errors.New("oci:// 制品本期不支持，请使用本地 tar.gz 路径")
	}

	f, err := os.Open(artifactURI)
	if err != nil {
		return nil, "", fmt.Errorf("读取制品失败: %w", err)
	}
	defer f.Close()

	// 先用 Stat 快速拒绝超限制品（symlink 仍以真实读取兜底）。
	if st, err := f.Stat(); err == nil && st.Size() > MaxArtifactSizeBytes {
		return nil, "", fmt.Errorf("制品超过大小上限 %d 字节", MaxArtifactSizeBytes)
	}
	// LimitReader 保证即使文件在 Stat 后增长/替换，也不会整包读入超限内容。
	data, err := io.ReadAll(io.LimitReader(f, MaxArtifactSizeBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("读取制品失败: %w", err)
	}
	if int64(len(data)) > MaxArtifactSizeBytes {
		return nil, "", fmt.Errorf("制品超过大小上限 %d 字节", MaxArtifactSizeBytes)
	}
	sum := sha256.Sum256(data)
	sha256hex := hex.EncodeToString(sum[:])

	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("gzip 解压失败: %w", err)
	}
	defer gz.Close()

	if err := os.RemoveAll(destDir); err != nil {
		return nil, "", fmt.Errorf("清空解压目录失败: %w", err)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, "", fmt.Errorf("创建解压目录失败: %w", err)
	}

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, "", fmt.Errorf("tar 解析失败: %w", err)
		}
		if err := extractTarEntry(destDir, tr, hdr); err != nil {
			return nil, "", err
		}
	}

	raw, err := os.ReadFile(filepath.Join(destDir, "manifest.json"))
	if err != nil {
		return nil, "", fmt.Errorf("制品缺失 manifest.json: %w", err)
	}
	var em ExternalManifest
	// strict schema：未知 key 拒绝（含嵌套 permission_manifest）。
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&em); err != nil {
		return nil, "", fmt.Errorf("manifest.json 解析失败: %w", err)
	}
	if strings.TrimSpace(em.AdapterID) == "" {
		return nil, "", errors.New("manifest.json adapter_id 不能为空")
	}
	if strings.TrimSpace(em.Entrypoint) == "" {
		return nil, "", errors.New("manifest.json entrypoint 不能为空")
	}
	if em.Checksum != "" && em.Checksum != sha256hex {
		return nil, "", fmt.Errorf("SHA256 不符: 声明 %s，实际 %s", em.Checksum, sha256hex)
	}
	entry := filepath.Join(destDir, filepath.Clean(em.Entrypoint))
	if rel, err := filepath.Rel(destDir, entry); err != nil || strings.HasPrefix(rel, "..") {
		return nil, "", errors.New("manifest.json entrypoint 越界")
	}
	if err := checkExecutable(entry); err != nil {
		return nil, "", err
	}
	return &em, sha256hex, nil
}

// extractTarEntry 解压单个 tar 条目，拒绝路径穿越与符号链接逃逸。
func extractTarEntry(destDir string, tr *tar.Reader, hdr *tar.Header) error {
	name := filepath.Clean(hdr.Name)
	if name == "." || strings.HasPrefix(name, "/") || filepath.IsAbs(name) {
		return fmt.Errorf("tar 条目非法路径 %q", hdr.Name)
	}
	target := filepath.Join(destDir, name)
	// 防止 ../ 逃逸。
	rel, err := filepath.Rel(destDir, target)
	if err != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("tar 条目越界 %q", hdr.Name)
	}

	switch hdr.Typeflag {
	case tar.TypeDir:
		return os.MkdirAll(target, 0o755)
	case tar.TypeReg:
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := hdr.FileInfo().Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, tr); err != nil {
			_ = f.Close()
			return err
		}
		return f.Close()
	default:
		// 忽略符号链接/硬链接等特殊条目（制品只允许普通文件与目录）。
		return nil
	}
}

// checkExecutable 校验 entrypoint 存在且为可执行普通文件。
func checkExecutable(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("entrypoint 不存在: %s", path)
	}
	if info.IsDir() {
		return fmt.Errorf("entrypoint 是目录: %s", path)
	}
	if info.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("entrypoint 不可执行: %s", path)
	}
	return nil
}
