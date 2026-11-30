package pulsar

import (
	"reflect"
	"testing"
)

func TestExtractSequences(t *testing.T) {
	out := `----- got message -----
publishTime:[1], eventTime:[0], key:[null], properties:[], content:seq-0
----- got message -----
publishTime:[2], eventTime:[0], key:[null], properties:[], content:seq-1
----- got message -----
publishTime:[3], eventTime:[0], key:[null], properties:[], content:seq-2
`
	got := extractSequences(out)
	if !reflect.DeepEqual(got, []int{0, 1, 2}) {
		t.Fatalf("应提取 [0 1 2]，got %v", got)
	}
}

func TestSequencesComplete(t *testing.T) {
	// 完整连续。
	if !sequencesComplete([]int{2, 0, 1}, 3) {
		t.Fatal("[0,1,2] 乱序但完整应判通过")
	}
	// 丢失。
	if sequencesComplete([]int{0, 1, 3}, 4) {
		t.Fatal("丢失 seq-2 应判失败")
	}
	// 重复。
	if sequencesComplete([]int{0, 0, 1}, 3) {
		t.Fatal("重复 seq-0 应判失败")
	}
	// 数量不足。
	if sequencesComplete([]int{0, 1}, 3) {
		t.Fatal("数量不足应判失败")
	}
}

func TestAggregateTopicStats(t *testing.T) {
	raw := map[string]interface{}{
		"public/default": map[string]interface{}{
			"bundle": map[string]interface{}{
				"persistent": map[string]interface{}{
					"persistent://public/default/t1": map[string]interface{}{
						"publishers": []interface{}{
							map[string]interface{}{"msgRateIn": 10.0, "msgThroughputIn": 100.0},
							map[string]interface{}{"msgRateIn": 20.0, "msgThroughputIn": 200.0},
						},
						"subscriptions": map[string]interface{}{
							"sub1": map[string]interface{}{
								"msgRateOut": 5.0, "msgThroughputOut": 50.0, "msgBacklog": 100.0,
								"consumers": []interface{}{map[string]interface{}{}, map[string]interface{}{}},
							},
						},
					},
				},
			},
		},
	}
	s := &topicStats{}
	aggregateTopicStats(raw, s)
	if s.publishRate != 30.0 {
		t.Fatalf("publishRate 应为 30，got %v", s.publishRate)
	}
	if s.publisherCount != 2 {
		t.Fatalf("publisherCount 应为 2，got %d", s.publisherCount)
	}
	if s.consumeRate != 5.0 {
		t.Fatalf("consumeRate 应为 5，got %v", s.consumeRate)
	}
	if s.backlog != 100 {
		t.Fatalf("backlog 应为 100，got %d", s.backlog)
	}
	if s.consumerCount != 2 {
		t.Fatalf("consumerCount 应为 2，got %d", s.consumerCount)
	}
}
