package controlplane

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

func AdmissionEventSink(repo *store.Repository) adapter.AdmissionSink {
	if repo == nil {
		return nil
	}
	return func(e adapter.AdmissionRejection) error {
		return emitAdmissionEvent(repo, e)
	}
}

func emitAdmissionEvent(repo *store.Repository, e adapter.AdmissionRejection) (err error) {
	err = repo.DB().Create(&model.AdmissionEvent{
		Stage:        e.Stage,
		CandidateID:  e.CandidateID,
		RoleID:       e.RoleID,
		FormID:       e.FormID,
		Verdict:      string(e.Verdict),
		Code:         e.Code,
		Reason:       e.Reason,
		CounterValue: e.CounterValue,
	}).Error
	return err
}

func (h *ProgramHandler) AdmissionEvents(c *gin.Context) {
	id := c.Param("id")
	if !h.reg.Exists(id) {
		writeProgramError(c, ErrProgramNotFound)
		return
	}
	if h.repo == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用，无法读取准入事件"})
		return
	}
	rows := []model.AdmissionEvent{}
	err := h.repo.DB().WithContext(c.Request.Context()).
		Where("candidate_id LIKE ?", "%"+adapter.CandidateSuffix(id)).
		Order("candidate_id, stage, role_id, counter_value").Find(&rows).Error
	if err != nil {
		writeProgramError(c, err)
		return
	}
	c.JSON(http.StatusOK, rows)
}
