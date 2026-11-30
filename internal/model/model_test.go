// P1-01 核心数据模型测试（对应 docs《核心数据模型》3~7 节）。
package model

import (
	"strings"
	"testing"
)

func TestOrganizationDefaults(t *testing.T) {
	org := NewOrganization("数据平台部")
	if org.Name != "数据平台部" {
		t.Errorf("Name 期望 数据平台部，实际 %s", org.Name)
	}
	if org.Status != "ACTIVE" {
		t.Errorf("Status 默认应为 ACTIVE，实际 %s", org.Status)
	}
	if len(org.ID) < 4 || org.ID[:4] != "org_" {
		t.Errorf("ID 应以 org_ 开头，实际 %s", org.ID)
	}
}

func TestProjectBelongsToOrganization(t *testing.T) {
	org := NewOrganization("数据平台部")
	prj := NewProject(org.ID, "Data Infra Optimization")
	if prj.OrganizationID != org.ID {
		t.Errorf("Project 应关联 Organization")
	}
	if len(prj.ID) < 4 || prj.ID[:4] != "prj_" {
		t.Errorf("ID 应以 prj_ 开头，实际 %s", prj.ID)
	}
}

func TestWorkloadDefaults(t *testing.T) {
	wl := NewWorkload("prg_x", "mixed", "synthetic", map[string]interface{}{"rows": 3000000})
	if wl.Reproducible {
		t.Errorf("Reproducible 默认应为 false")
	}
}

func TestContractVersionedAndMandatory(t *testing.T) {
	cc := NewContract("prg_x", "checksum", "1.0", map[string]interface{}{})
	if cc.ContractVersion != "1.0" {
		t.Errorf("ContractVersion 应为 1.0")
	}
	if !cc.Mandatory {
		t.Errorf("Mandatory 默认应为 true")
	}
}

func TestTaskLinksAllEntities(t *testing.T) {
	task := NewTask("org_x", "prj_x", "prg_x", "pvr_x", "goal_x", "wl_x", "cc_x", "调优任务")
	if task.Status != "CREATED" {
		t.Errorf("Task 默认状态应为 CREATED，实际 %s", task.Status)
	}
	if task.GoalID != "goal_x" || task.CorrectnessContractID != "cc_x" {
		t.Errorf("Task 应关联 goal/workload/contract")
	}
	if len(task.ID) < 5 || task.ID[:5] != "task_" {
		t.Errorf("ID 应以 task_ 开头，实际 %s", task.ID)
	}
}

func TestAllEntityTypesConstructible(t *testing.T) {
	// 14 个实体都能构造，且 ID 前缀正确
	cases := []struct{ id, prefix string }{
		{NewOrganization("o").ID, "org_"},
		{NewProject("org_x", "p").ID, "prj_"},
		{NewProgram("org_x", "prj_x", "p", "batch", "git").ID, "prg_"},
		{NewProgramVersion("prg_x").ID, "pvr_"},
		{NewWorkload("prg_x", "w", "synthetic", nil).ID, "wl_"},
		{NewContract("prg_x", "c", "1.0", nil).ID, "cc_"},
		{NewGoal("prg_x", "g", nil, nil, nil, nil).ID, "goal_"},
		{NewTask("o", "p", "prg", "pvr", "g", "w", "c", "t").ID, "task_"},
		{NewCandidate("task_x", "PARAMETER", nil).ID, "cnd_"},
		{NewExperiment("task_x", "cnd_x", nil, nil).ID, "exp_"},
		{NewExperimentAttempt("exp_x", 1).ID, "att_"},
		{NewEvaluation("task_x", "cnd_x").ID, "eva_"},
		{NewArtifact("art_type", "s3://x", "hash").ID, "art_"},
		{NewAdapter("go-adapter", "LANGUAGE", "1.0.0", "1.0.0").ID, "adp_"},
	}
	for _, c := range cases {
		if !strings.HasPrefix(c.id, c.prefix) {
			t.Errorf("ID %s 应以 %s 开头", c.id, c.prefix)
		}
	}
}
