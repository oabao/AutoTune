package adapterwiring

// 本文件是 P1-3 T04 的 starrocks **三配置验收**（架构师指定）。
//
// # 为什么要分三种配置各跑一次
//
// 三种配置分别落在三个**不同**的判定位置，而它们的"后果"发生在**不同阶段**：
//
//	全配          ⇒ PASSED              ⇒ 资格层（不产生码）
//	缺 BE 端点    ⇒ PARTIALLY_UNPROBED  ⇒ 资格层（产生一个**不剥夺**的码）
//	FE 不可达     ⇒ BLOCKED             ⇒ **测量前**（跳过候选，不产生资格码）
//
// 最后一条最容易验错：`BLOCKED` 是「跳过」，`UNOBSERVED/DRIFTED` 才是「剥夺资格」。
// 两者生效阶段不同（测量前 vs 评价后），把它们混成一句断言，会写出
// 一条"看起来在验跳过、实际在验资格"的测试。
//
// 所以本文件对每个配置都断言**两件事**：
//
//	① 门禁结论 + Block 位（阶段：要不要测量）
//	② 资格码（阶段：测完的数据能不能用）—— 并显式断言 BLOCKED 时**没有**码

import (
	"net"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/starrocks"
)

// closedAddr 返回一个此刻必然无人监听的地址（用于构造 FE 不可达）。
func closedAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

// TestStarrocksThreeConfigsLandInDifferentStages 是 T04 的三配置验收。
func TestStarrocksThreeConfigsLandInDifferentStages(t *testing.T) {
	feLive := liveTCPStub(t) // FE 可达（TCP 建连成功即可，不握手）
	beStub := liveBEStub(t)  // BE /api/health 返回 200
	feDead := closedAddr(t)  // FE 不可达

	cases := []struct {
		name string
		dsn  string
		be   string // STARROCKS_BE_HTTP
		want adapter.GateStatus
		// wantBlock 表示「是否在测量前跳过」；与「是否剥夺资格」是两件事。
		wantBlock bool
		// wantCodes 是期望的资格码（BLOCKED 时必须为空 —— 没有数据可谈资格）。
		wantCodes []string
	}{
		{
			name:      "全配（FE 可达 + BE 健康）",
			dsn:       "root@tcp(" + feLive + ")/",
			be:        beStub,
			want:      adapter.GatePassed,
			wantBlock: false,
			wantCodes: nil,
		},
		{
			name:      "缺 STARROCKS_BE_HTTP（只在资格层留保留）",
			dsn:       "root@tcp(" + feLive + ")/",
			be:        "",
			want:      adapter.GatePartiallyUnprobed,
			wantBlock: false,
			wantCodes: []string{adapter.QualDependencyPartiallyUnprobed},
		},
		{
			name:      "FE 不可达（测量前跳过，不是剥夺资格）",
			dsn:       "root@tcp(" + feDead + ")/",
			be:        beStub,
			want:      adapter.GateBlocked,
			wantBlock: true,
			wantCodes: nil,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("STARROCKS_BE_HTTP", c.be)
			a := starrocks.New(c.dsn)

			snap := adapter.SnapshotDependencies(a)
			gate := adapter.GateDependencies(snap, adapter.DependencyPolicy{})

			if gate.Status != c.want {
				t.Fatalf("结论应为 %s，实际 %s（%s）", c.want, gate.Status, gate.Reason)
			}
			// ① 阶段：要不要测量。
			if gate.Block != c.wantBlock {
				t.Fatalf("Block 应为 %v，实际 %v（%s）—— Block 决定「测量前跳过」，"+
					"与「测完剥夺资格」是不同阶段", c.wantBlock, gate.Block, gate.Reason)
			}
			// ② 阶段：测完的数据能不能用。
			codes := gate.QualificationCodes
			if len(codes) != len(c.wantCodes) {
				t.Fatalf("资格码应 %v，实际 %v", c.wantCodes, codes)
			}
			for i := range codes {
				if codes[i] != c.wantCodes[i] {
					t.Fatalf("资格码应 %v，实际 %v", c.wantCodes, codes)
				}
			}
			// BLOCKED 时**必须没有码**：没有数据，就没有「这份数据能不能用」可谈。
			// 这一条是「跳过 ≠ 剥夺」的可执行形式。
			if gate.Block && len(codes) != 0 {
				t.Fatalf("被跳过的候选不该挂资格码（跳过≠剥夺）: %v", codes)
			}
			// PARTIALLY_UNPROBED 必须**不剥夺**：否则「少配一个环境变量」又变成
			// 「所有数据不可用」。
			for _, code := range codes {
				wantDisq := code != adapter.QualDependencyPartiallyUnprobed
				if got := adapter.DependencyQualificationDisqualifies(code); got != wantDisq {
					t.Fatalf("码 %s 的剥夺语义错误：期望 %v 实际 %v", code, wantDisq, got)
				}
			}
			// 用户自救信息：缺 BE 时原因里必须点名环境变量。
			if c.be == "" {
				if len(gate.NotProbedNotes) == 0 ||
					!strings.Contains(gate.NotProbedNotes[0], "STARROCKS_BE_HTTP") {
					t.Fatalf("缺 BE 端点的原因应点名 STARROCKS_BE_HTTP: %v", gate.NotProbedNotes)
				}
			}
		})
	}
}
