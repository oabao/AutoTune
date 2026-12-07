package main

import "testing"

func TestParallelSumCorrectness(t *testing.T) {
	for _, size := range []int{10, 1000, 100000} {
		for _, workers := range []int{1, 4, 16} {
			sum := parallelSum(size, workers, 0)
			expected := int64(size) * int64(size-1) / 2
			if sum != expected {
				t.Errorf("size=%d workers=%d: sum=%d expected=%d（并发求和丢失数据）", size, workers, sum, expected)
			}
		}
	}
}

func TestParallelSumWithBuffer(t *testing.T) {
	sum := parallelSum(100000, 8, 32)
	expected := int64(100000) * int64(99999) / 2
	if sum != expected {
		t.Errorf("带缓冲并发求和错误: sum=%d expected=%d", sum, expected)
	}
}

func TestRunOnceCorrectness(t *testing.T) {
	r := runOnce(4, 0, 100000)
	if !r.Correctness {
		t.Errorf("runOnce 正确性校验失败")
	}
	if r.Checksum == "" {
		t.Errorf("checksum 不应为空")
	}
	if r.Throughput <= 0 {
		t.Errorf("throughput 应为正数")
	}
}

func TestChecksumDeterministic(t *testing.T) {
	c1 := checksumOf(123456789)
	c2 := checksumOf(123456789)
	if c1 != c2 {
		t.Errorf("相同输入 checksum 应一致")
	}
	if checksumOf(1) == checksumOf(2) {
		t.Errorf("不同输入 checksum 应不同")
	}
}

// B1 修复回归：size=0 时 parallelSum 不应除零 panic。
func TestParallelSumZeroSize(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("parallelSum(0,...) 不应 panic: %v", r)
		}
	}()
	if sum := parallelSum(0, 4, 0); sum != 0 {
		t.Errorf("size=0 应返回 0，实际 %d", sum)
	}
}

// B1 修复回归：size<=0 时 runOnce 不应 panic，且正确性应判定失败。
func TestRunOnceInvalidSize(t *testing.T) {
	r := runOnce(4, 0, 0)
	if r.Correctness {
		t.Errorf("size<=0 应判定正确性失败")
	}
}

// B2 修复回归：benchmark 应真实采集 CPU/Memory/checksum，correctness 非硬编码。
func TestRunBenchmarkCollectsResources(t *testing.T) {
	r := runBenchmark(4, 0, 100000)
	if !r.Correctness {
		t.Errorf("benchmark 正确性应通过")
	}
	if r.CPUSeconds <= 0 {
		t.Errorf("benchmark 应采集 CPU 时间，实际 %v", r.CPUSeconds)
	}
	if r.MemoryBytes <= 0 {
		t.Errorf("benchmark 应采集内存，实际 %d", r.MemoryBytes)
	}
	if r.Checksum == "" {
		t.Errorf("benchmark 应有 checksum")
	}
}
