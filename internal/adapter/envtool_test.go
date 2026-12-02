package adapter

import "testing"

// TestHostToolchainRequired 校验「宿主工具链门禁」判定（D2）。
//
// 关键契约：
//   - nil / local 仍要求宿主工具链（本机模式零回归，现有 10 个 demo 的门禁行为不变）；
//   - docker / remote 不再以宿主探测结果否决执行（工具链由环境提供）。
func TestHostToolchainRequired(t *testing.T) {
	cases := []struct {
		name string
		env  *Environment
		want bool
	}{
		{"nil 环境按 local 处理", nil, true},
		{"空 Kind 按 local 处理", &Environment{}, true},
		{"local 需要宿主工具链", &Environment{Kind: EnvLocal}, true},
		{"docker 不需要宿主工具链", &Environment{Kind: EnvDocker, Image: "golang:1.22"}, false},
		{"remote 不需要宿主工具链", &Environment{Kind: EnvRemote, Host: "10.0.0.1"}, false},
		{"未知类型保守门禁", &Environment{Kind: EnvKind("k8s")}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := HostToolchainRequired(tc.env); got != tc.want {
				t.Fatalf("HostToolchainRequired(%+v) = %v, want %v", tc.env, got, tc.want)
			}
		})
	}
}

// TestHostToolchainRequiredDockerIgnoresImage 明确「与镜像无关」：只要不是 docker/remote 就门禁，
// docker 环境即便镜像为空也不因宿主探测被否决（缺镜像是 CheckEnvironment 的职责）。
func TestHostToolchainRequiredDockerWithoutImage(t *testing.T) {
	if HostToolchainRequired(&Environment{Kind: EnvDocker}) {
		t.Fatal("docker 环境不应要求宿主工具链（镜像校验由 CheckEnvironment 负责）")
	}
}
