// Package controlplane 提供控制平面业务逻辑（对应 docs《ControlPlane》4 节用户旅程）。
package controlplane

import (
	"errors"

	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

// Service 控制平面业务服务。
type Service struct {
	repo *store.Repository
}

func NewService(repo *store.Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) CreateOrganization(name string) (*model.Organization, error) {
	org := model.NewOrganization(name)
	return org, s.repo.Create(org)
}

func (s *Service) CreateProject(orgID, name string) (*model.Project, error) {
	prj := model.NewProject(orgID, name)
	return prj, s.repo.Create(prj)
}

func (s *Service) AddProgram(orgID, projectID, name, programType, sourceType string) (*model.Program, error) {
	prg := model.NewProgram(orgID, projectID, name, programType, sourceType)
	if err := s.repo.Create(prg); err != nil {
		return nil, err
	}
	// 接入程序自动创建初始版本（docs 3.5：任务必须绑定版本）
	ver := model.NewProgramVersion(prg.ID)
	if err := s.repo.Create(ver); err != nil {
		return nil, err
	}
	return prg, nil
}

func (s *Service) AddWorkload(programID, name, workloadType string,
	config map[string]interface{}, datasetHash string) (*model.Workload, error) {
	wl := model.NewWorkload(programID, name, workloadType, config)
	wl.DatasetHash = datasetHash
	return wl, s.repo.Create(wl)
}

func (s *Service) AddContract(programID, name, version string,
	schema map[string]interface{}) (*model.CorrectnessContract, error) {
	cc := model.NewContract(programID, name, version, schema)
	return cc, s.repo.Create(cc)
}

func (s *Service) AddGoal(programID, name string, objective, constraint,
	budget map[string]interface{}) (*model.OptimizationGoal, error) {
	goal := model.NewGoal(programID, name, objective, constraint, nil, budget)
	return goal, s.repo.Create(goal)
}

// CreateTask 创建优化任务，校验程序/版本/目标/测试集/契约完备（docs 14.1 时序）。
func (s *Service) CreateTask(programID, taskName string) (*model.OptimizationTask, error) {
	prg, err := s.repo.GetProgram(programID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, errors.New("程序不存在")
		}
		return nil, err
	}

	versions, err := s.repo.ListProgramVersions(programID)
	if err != nil {
		return nil, err
	}
	if len(versions) == 0 {
		return nil, errors.New("程序缺少版本，无法创建任务")
	}

	goals, err := s.repo.ListGoals(programID)
	if err != nil {
		return nil, err
	}
	if len(goals) == 0 {
		return nil, errors.New("缺少优化目标，请先定义 Goal")
	}

	workloads, err := s.repo.ListWorkloads(programID)
	if err != nil {
		return nil, err
	}
	if len(workloads) == 0 {
		return nil, errors.New("缺少测试集（Workload），请先配置")
	}

	contracts, err := s.repo.ListContracts(programID)
	if err != nil {
		return nil, err
	}
	if len(contracts) == 0 {
		return nil, errors.New("缺少正确性契约，请先定义")
	}

	task := model.NewTask(prg.OrganizationID, prg.ProjectID, programID,
		versions[0].ID, goals[0].ID, workloads[0].ID, contracts[0].ID, taskName)
	return task, s.repo.Create(task)
}
