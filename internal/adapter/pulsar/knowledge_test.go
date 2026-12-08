package pulsar

import "testing"

// TestPulsarKnowledge 校验 Pulsar 领域知识的自洽性。
//
// 迁自 internal/knowledge/domain/domain_test.go（随知识本体一起迁）。
func TestPulsarKnowledge(t *testing.T) {
	ks := PulsarKnowledge()
	if len(ks) == 0 {
		t.Fatalf("Pulsar 领域知识不应为空")
	}
	for _, k := range ks {
		if err := k.Validate(); err != nil {
			t.Errorf("知识 %s 校验失败: %v", k.ID, err)
		}
	}
}
