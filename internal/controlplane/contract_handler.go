package controlplane

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/auth"
	"rsi-platform/internal/contract"
	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

type contractEndpoint func(*gin.Context, *store.Repository, contract.Actor) error

// Both control-plane entry points mount this authenticated group at /api/v1.
func RegisterContractLifecycleRoutes(parent gin.IRouter, repo *store.Repository, signer *auth.Signer) {
	g := parent.Group("/contract-lifecycles", contractAuthentication(signer))
	endpoint := func(op contract.Action, handle contractEndpoint) gin.HandlerFunc {
		return func(c *gin.Context) {
			value, _ := c.Get(contractActorKey)
			actor, _ := value.(contract.Actor)
			if err := actor.Authorize(op); err != nil {
				writeLifecycleError(c, err)
				return
			}
			if repo == nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"code": "CONTRACT_STORE_UNAVAILABLE", "error": "契约存储不可用"})
				return
			}
			if err := handle(c, repo.WithContext(c.Request.Context()), actor); err != nil {
				writeLifecycleError(c, err)
			}
		}
	}
	g.POST("", endpoint(contract.Create, createContractDraft))
	g.PUT("/:id/draft", endpoint(contract.EditDraft, mutateContract(contract.EditDraft)))
	g.GET("/:id", endpoint(contract.Read, getLifecycleContract))
	g.GET("/:id/versions", endpoint(contract.Read, listLifecycleVersions))
	g.GET("/:id/versions/:version", endpoint(contract.Reference, referenceContract))
	g.GET("/:id/audit", endpoint(contract.Read, listLifecycleAudit))
	for _, op := range []contract.Action{
		contract.Validate, contract.SubmitApproval, contract.Approve, contract.Reject,
		contract.Unfreeze, contract.Regenerate, contract.Regenerated,
	} {
		g.POST("/:id/"+string(op), endpoint(op, mutateContract(op)))
	}
}

func writeContractVersion(c *gin.Context, status int, revision int64, body any) {
	c.Header("ETag", strconv.Quote(strconv.FormatInt(revision, 10)))
	c.JSON(status, body)
}

func createContractDraft(c *gin.Context, repo *store.Repository, actor contract.Actor) error {
	draft, err := contractJSON[model.ContractDraft](c, false)
	if err != nil {
		return err
	}
	row, err := repo.CreateDraft(actor, draft)
	if err != nil {
		return err
	}
	writeContractVersion(c, http.StatusCreated, row.RowVersion, row)
	return nil
}

func getLifecycleContract(c *gin.Context, repo *store.Repository, actor contract.Actor) error {
	row, err := repo.GetContractRecord(actor, c.Param("id"), c.Query("version"))
	if err != nil {
		return err
	}
	writeContractVersion(c, http.StatusOK, row.RowVersion, row)
	return nil
}

func listLifecycleVersions(c *gin.Context, repo *store.Repository, actor contract.Actor) error {
	rows, err := repo.ListContractVersions(actor, c.Param("id"))
	if err == nil {
		c.JSON(http.StatusOK, gin.H{"items": rows})
	}
	return err
}

func listLifecycleAudit(c *gin.Context, repo *store.Repository, actor contract.Actor) error {
	events, err := repo.ListContractAudit(actor, c.Param("id"))
	if err == nil {
		c.JSON(http.StatusOK, gin.H{"items": events})
	}
	return err
}

func referenceContract(c *gin.Context, repo *store.Repository, actor contract.Actor) error {
	ref, err := repo.ReferenceFrozenContract(actor, contract.ContractReference{
		ContractID: c.Param("id"), Version: c.Param("version"), Hash: c.Query("hash"),
	})
	if err == nil {
		c.JSON(http.StatusOK, ref)
	}
	return err
}

func writeLifecycleError(c *gin.Context, err error) {
	var code contract.Code
	var status int
	switch {
	case errors.Is(err, store.ErrContractVersionExists):
		status, code = http.StatusConflict, "VERSION_CONFLICT"
	case errors.Is(err, store.ErrVersionConflict):
		status, code = http.StatusPreconditionFailed, "VERSION_CONFLICT"
	case errors.As(err, &code):
		switch code {
		case contract.NotFound:
			status = http.StatusNotFound
		case contract.Forbidden, contract.UnfreezeForbidden:
			status = http.StatusForbidden
		case contract.Immutable, contract.InvalidTransition, contract.StaleHash, contract.HashMismatch:
			status = http.StatusConflict
		case contract.PreconditionRequired:
			status = http.StatusPreconditionRequired
		default:
			status = http.StatusBadRequest
		}
	default:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"code": "CONTRACT_STORE_ERROR", "error": "契约存储操作失败"})
		return
	}
	c.JSON(status, gin.H{"code": code, "error": err.Error()})
}
