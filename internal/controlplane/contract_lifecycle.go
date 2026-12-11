package controlplane

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/auth"
	"rsi-platform/internal/contract"
	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

const contractActorKey = "contract_lifecycle_principal"

func contractAuthentication(signer *auth.Signer) gin.HandlerFunc {
	var services *auth.Signer
	if signer != nil {
		services = signer.ContractServices()
	}
	return func(c *gin.Context) {
		token, ok := bearerToken(c.GetHeader("Authorization"))
		if !ok || signer == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": "UNAUTHENTICATED", "error": "未认证"})
			return
		}
		claims, err := signer.Verify(token)
		kind := contract.Human
		if err != nil {
			claims, err = services.Verify(token)
			if err != nil {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": "UNAUTHENTICATED", "error": "未认证"})
				return
			}
			// A service credential can never become a human login, even if its
			// signed role slot contains a human role or the literal HUMAN.
			switch contract.ActorKind(claims.Role) {
			case contract.Platform, contract.Agent, contract.Model, contract.Task:
				kind = contract.ActorKind(claims.Role)
			default:
				kind = ""
			}
		}
		c.Set(contractActorKey, contract.Actor{Kind: kind, ID: claims.Sub, Role: claims.Role, Org: claims.Org})
		c.Next()
	}
}

func contractMatch(c *gin.Context) (int64, error) {
	tags := c.Request.Header.Values("If-Match")
	if len(tags) == 0 || (len(tags) == 1 && strings.TrimSpace(tags[0]) == "") {
		return 0, contract.PreconditionRequired
	}
	if len(tags) != 1 {
		return 0, fmt.Errorf("%w: one If-Match value required", contract.InvalidRequest)
	}
	s := strings.TrimSpace(tags[0])
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v < 1 || strconv.FormatInt(v, 10) != s {
		return 0, fmt.Errorf("%w: If-Match must contain a positive row_version", contract.InvalidRequest)
	}
	return v, nil
}

func contractJSON[T any](c *gin.Context, optional bool) (T, error) {
	var zero T
	var value *T
	dec := json.NewDecoder(c.Request.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(&value)
	if optional && errors.Is(err, io.EOF) {
		return zero, nil
	}
	if err != nil {
		return zero, fmt.Errorf("%w: %v", contract.InvalidRequest, err)
	}
	if value == nil {
		return zero, fmt.Errorf("%w: JSON object required", contract.InvalidRequest)
	}
	if err := dec.Decode(&json.RawMessage{}); err != io.EOF {
		return zero, fmt.Errorf("%w: expected a single JSON object", contract.InvalidRequest)
	}
	return *value, nil
}

func decodeContractChange(c *gin.Context, op contract.Action) (store.ContractChange, error) {
	var change store.ContractChange
	switch op {
	case contract.Validate:
		body, err := contractJSON[struct {
			ValidationArtifacts []string `json:"validation_artifacts"`
		}](c, false)
		change.ValidationArtifacts = body.ValidationArtifacts
		return change, err
	case contract.Approve:
		body, err := contractJSON[struct {
			ContractHash string `json:"contract_hash"`
			ApprovedBy   string `json:"approved_by"`
			Reason       string `json:"reason"`
		}](c, false)
		change.ReviewedHash, change.ApprovedBy, change.Reason = body.ContractHash, body.ApprovedBy, body.Reason
		return change, err
	case contract.Reject:
		body, err := contractJSON[struct {
			Reason string `json:"reason"`
		}](c, false)
		change.Reason = body.Reason
		return change, err
	case contract.EditDraft, contract.Regenerated:
		draft, err := contractJSON[model.ContractDraft](c, false)
		change.Draft = &draft
		return change, err
	case contract.SubmitApproval, contract.Regenerate:
		_, err := contractJSON[struct{}](c, true)
		return change, err
	default:
		return change, contract.InvalidTransition
	}
}

func mutateContract(op contract.Action) contractEndpoint {
	return func(c *gin.Context, repo *store.Repository, actor contract.Actor) error {
		expected, err := contractMatch(c)
		if err != nil {
			return err
		}
		if op == contract.Unfreeze {
			cmd, err := contractJSON[store.UnfreezeCommand](c, false)
			if err != nil {
				return err
			}
			fork, err := repo.UnfreezeContract(actor, c.Param("id"), expected, cmd)
			if err != nil {
				return err
			}
			writeContractVersion(c, http.StatusCreated, fork.NewVersion.RowVersion, fork)
			return nil
		}
		change, err := decodeContractChange(c, op)
		if err != nil {
			return err
		}
		row, err := repo.UpdateStateCAS(actor, c.Param("id"), expected, op, change)
		if err != nil {
			return err
		}
		writeContractVersion(c, http.StatusOK, row.RowVersion, row)
		return nil
	}
}
