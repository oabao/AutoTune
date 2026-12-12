package controlplane

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/artifact"
	"rsi-platform/internal/auth"
	"rsi-platform/internal/contract"
	"rsi-platform/internal/model"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
	"rsi-platform/tests/contractfixture"
)

const lifecyclePath = "/api/v1/contract-lifecycles"

type lifecycleClient struct {
	router  *gin.Engine
	signer  *auth.Signer
	archive *artifact.Manager
}

func newLifecycleClient(t *testing.T) lifecycleClient {
	t.Helper()
	router, signer := newTestRouter(t)
	return lifecycleClient{router, signer, artifact.NewManager(t.TempDir(), store.NewRepository(cpTestDB(t)))}
}

func lifecycleUser(role string) contract.Actor {
	return contract.Actor{Kind: contract.Human, ID: "subject-" + role, Role: role, Org: "org-a1"}
}

func lifecycleMachine(kind contract.ActorKind) contract.Actor {
	return contract.Actor{Kind: kind, ID: "service-" + string(kind), Role: string(kind), Org: "org-a1"}
}

func (client lifecycleClient) newRequest(t *testing.T, method, path string, actor contract.Actor, tag string, data any) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	if data != nil {
		if err := json.NewEncoder(&buf).Encode(data); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User-Role", rbac.RoleOrgAdmin)
	req.Header.Set("X-Actor-Type", "HUMAN")
	if tag != "" {
		req.Header.Set("If-Match", tag)
	}
	if actor.ID != "" {
		signer := client.signer
		if actor.Kind != contract.Human {
			signer = signer.ContractServices()
		}
		token, _, err := signer.Issue(actor.ID, actor.Role, actor.Org)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}

func (client lifecycleClient) request(t *testing.T, method, path string, actor contract.Actor, tag string, data any) *httptest.ResponseRecorder {
	t.Helper()
	req := client.newRequest(t, method, path, actor, tag, data)
	w := httptest.NewRecorder()
	client.router.ServeHTTP(w, req)
	return w
}

func lifecycleBody[T any](t *testing.T, w *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if w.Code != status {
		t.Fatalf("HTTP %d (want %d): %s", w.Code, status, w.Body.String())
	}
	var body T
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func lifecycleError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	body := lifecycleBody[map[string]string](t, w, status)
	if body["code"] != code || body["error"] == "" {
		t.Fatalf("expected %s, got %v", code, body)
	}
}

func lifecycleRow(t *testing.T, w *httptest.ResponseRecorder, status int, state contract.FreezeState) *model.ContractRecord {
	t.Helper()
	row := lifecycleBody[model.ContractRecord](t, w, status)
	if row.FreezeState != state || row.RowVersion < 1 || row.ContractID == "" || w.Header().Get("ETag") != fmt.Sprintf(`"%d"`, row.RowVersion) {
		t.Fatalf("ETag=%q, expected state=%s, got %+v", w.Header().Get("ETag"), state, row)
	}
	return &row
}

func (client lifecycleClient) draft(t *testing.T) *model.ContractRecord {
	t.Helper()
	return lifecycleRow(t, client.request(t, "POST", lifecyclePath, lifecycleUser(rbac.RoleDeveloper), "", contractfixture.Draft()), 201, contract.Draft)
}

func (client lifecycleClient) post(t *testing.T, row *model.ContractRecord, action string, actor contract.Actor, body any) *httptest.ResponseRecorder {
	t.Helper()
	return client.request(t, "POST", lifecyclePath+"/"+row.ContractID+"/"+action, actor, fmt.Sprintf(`"%d"`, row.RowVersion), body)
}

func (client lifecycleClient) validate(t *testing.T, row *model.ContractRecord) *model.ContractRecord {
	t.Helper()
	ids := contractfixture.Reports(t, client.archive, row, nil)
	res := client.post(t, row, "validate", lifecycleUser(rbac.RoleDeveloper), gin.H{"validation_artifacts": ids})
	return lifecycleRow(t, res, 200, contract.Validated)
}

func (client lifecycleClient) submit(t *testing.T, row *model.ContractRecord) *model.ContractRecord {
	t.Helper()
	pending := lifecycleRow(t, client.post(t, row, "submit-approval", lifecycleMachine(contract.Platform), nil), 200, contract.PendingApproval)
	if pending.Approval == nil || pending.Approval.Status != "PENDING" || pending.Approval.ContractHash != row.ContractHash {
		t.Fatalf("missing pending approval: %+v", pending.Approval)
	}
	return pending
}

func review(row *model.ContractRecord, reviewer contract.Actor) gin.H {
	return gin.H{"contract_hash": row.ContractHash, "approved_by": reviewer.ID, "reason": "确认正确性、依赖能力和回滚证据"}
}

func unfreezeBody(row *model.ContractRecord) gin.H {
	return gin.H{"contract_hash": row.ContractHash, "confirmed": true, "category": "DEPENDENCY_CHANGED", "text": "依赖配置和版本已经发生变更，需要重新验证"}
}

func TestContractLifecycleHTTP(t *testing.T) {
	client := newLifecycleClient(t)
	owner, reviewer := lifecycleUser(rbac.RoleProjectOwner), lifecycleUser(rbac.RoleApprover)
	platform, agent := lifecycleMachine(contract.Platform), lifecycleMachine(contract.Agent)
	draft := client.draft(t)
	if draft.Version != "1.0.0" || draft.RowVersion != 1 || draft.Approval != nil || draft.Unfreeze != nil ||
		draft.OrganizationID != owner.Org || len(draft.Content) != 10 || len(draft.ValidationArtifacts) != 0 ||
		draft.SourceCommit == "" || draft.SchemaVersion != contract.SchemaVersion {
		t.Fatalf("draft: %+v", draft)
	}
	path := lifecyclePath + "/" + draft.ContractID
	validated := client.validate(t, draft)
	if len(validated.ValidationArtifacts) != 10 || validated.Approval != nil {
		t.Fatalf("validated evidence or approval: %+v", validated)
	}
	for _, a := range validated.ValidationArtifacts {
		if a.ArtifactID == "" || a.Version != draft.Version || a.ContractID != draft.ContractID || a.InputHash != draft.ContractHash ||
			a.Status != "PASS" || a.ObservedAt.IsZero() || !strings.Contains(a.EvidenceURI, "/sha256:") {
			t.Fatalf("unbound evidence: %+v", a)
		}
	}
	pending := client.submit(t, validated)
	frozen := lifecycleRow(t, client.post(t, pending, "approve", reviewer, review(pending, reviewer)), 200, contract.Frozen)
	if frozen.Approval == nil || frozen.Approval.Status != "APPROVED" || frozen.Approval.ApprovedBy != reviewer.ID || frozen.Approval.ApprovedAt == nil {
		t.Fatalf("frozen without review: %+v", frozen)
	}
	snapshot := lifecycleRow(t, client.request(t, "GET", path, owner, "", nil), 200, contract.Frozen)
	forkRes := client.post(t, frozen, "unfreeze", owner, unfreezeBody(frozen))
	fork := lifecycleBody[store.ContractFork](t, forkRes, 201)
	if fork.OldVersion == nil || fork.NewVersion == nil {
		t.Fatalf("missing fork versions: %+v", fork)
	}
	child := fork.NewVersion
	if !reflect.DeepEqual(*fork.OldVersion, *snapshot) || child.Version != "1.0.1" || child.FreezeState != contract.Unfrozen ||
		child.RowVersion != snapshot.RowVersion+1 || child.Approval != nil || child.Unfreeze == nil || len(child.ValidationArtifacts) != 0 ||
		forkRes.Header().Get("ETag") != fmt.Sprintf(`"%d"`, child.RowVersion) {
		t.Fatalf("fork snapshot/ETag: %+v", fork)
	}
	lifecycleError(t, client.post(t, frozen, "unfreeze", owner, unfreezeBody(frozen)), 409, "VERSION_CONFLICT")
	lifecycleError(t, client.post(t, frozen, "regenerate", platform, nil), 412, "VERSION_CONFLICT")
	regen := lifecycleRow(t, client.post(t, child, "regenerate", platform, nil), 200, contract.Regenerating)
	newDraft := contractfixture.Draft()
	newDraft.SourceCommit = "new-source-commit"
	next := lifecycleRow(t, client.post(t, regen, "regenerated", agent, newDraft), 200, contract.Draft)
	if next.Version != child.Version || next.ContractHash == frozen.ContractHash || next.Unfreeze == nil || next.Unfreeze.PreviousVersion != frozen.Version ||
		next.Unfreeze.Category != "DEPENDENCY_CHANGED" || next.Unfreeze.Actor != owner.ID || next.Unfreeze.At.IsZero() {
		t.Fatalf("regenerated draft: %+v", next)
	}
	old := lifecycleRow(t, client.request(t, "GET", path+"?version=1.0.0", owner, "", nil), 200, contract.Frozen)
	if !reflect.DeepEqual(*old, *snapshot) {
		t.Fatalf("old snapshot changed: before=%+v after=%+v", snapshot, old)
	}
	history := lifecycleBody[struct{ Items []model.ContractRecord }](t, client.request(t, "GET", path+"/versions", owner, "", nil), 200)
	if len(history.Items) != 2 || history.Items[0].Version != next.Version || history.Items[1].ContractHash != old.ContractHash {
		t.Fatalf("history %+v", history)
	}
	for _, role := range []string{rbac.RoleViewer, rbac.RolePerfEngineer, rbac.RoleAuditor} {
		ref := lifecycleBody[contract.ContractReference](t, client.request(t, "GET", path+"/versions/1.0.0?hash="+url.QueryEscape(old.ContractHash), lifecycleUser(role), "", nil), 200)
		if ref.ContractID != old.ContractID || ref.Version != old.Version || ref.Hash != old.ContractHash {
			t.Fatalf("reference for %s: %+v", role, ref)
		}
	}
	for _, id := range []string{"task-one", "task-two"} {
		task := lifecycleMachine(contract.Task)
		task.ID = id
		ref := lifecycleBody[contract.ContractReference](t, client.request(t, "GET", path+"/versions/1.0.0?hash="+old.ContractHash, task, "", nil), 200)
		if ref.ContractID != draft.ContractID || ref.Version != old.Version || ref.Hash != old.ContractHash {
			t.Fatalf("%s did not reference the old snapshot: %+v", id, ref)
		}
		lifecycleError(t, client.request(t, "GET", path, task, "", nil), 403, "CONTRACT_FORBIDDEN")
	}
	lifecycleError(t, client.request(t, "GET", path+"/versions/1.0.0?hash=wrong", owner, "", nil), 409, "HASH_MISMATCH")
	lifecycleError(t, client.request(t, "GET", path+"/versions/1.0.1?hash="+next.ContractHash, owner, "", nil), 409, "INVALID_TRANSITION")
	events := lifecycleBody[struct{ Items []model.AuditLog }](t, client.request(t, "GET", path+"/audit", owner, "", nil), 200)
	expected := []struct {
		action, version string
		from, to        contract.FreezeState
		actor           contract.Actor
		reason          string
	}{
		{"create", "1.0.0", "", contract.Draft, lifecycleUser(rbac.RoleDeveloper), ""},
		{"validate", "1.0.0", contract.Draft, contract.Validated, lifecycleUser(rbac.RoleDeveloper), ""},
		{"submit-approval", "1.0.0", contract.Validated, contract.PendingApproval, platform, ""},
		{"approve", "1.0.0", contract.PendingApproval, contract.Frozen, reviewer, frozen.Approval.Reason},
		{"unfreeze", "1.0.1", contract.Frozen, contract.Unfrozen, owner, child.Unfreeze.Text},
		{"regenerate", "1.0.1", contract.Unfrozen, contract.Regenerating, platform, ""},
		{"regenerated", "1.0.1", contract.Regenerating, contract.Draft, agent, ""},
	}
	if len(events.Items) != len(expected) {
		t.Fatalf("audit count %d (wanted %d): %+v", len(events.Items), len(expected), events.Items)
	}
	for i, want := range expected {
		event := events.Items[i]
		var detail store.ContractAuditDetail
		if err := json.Unmarshal([]byte(event.Detail), &detail); err != nil {
			t.Fatal(err)
		}
		hash := old.ContractHash
		if want.action == "regenerated" {
			hash = next.ContractHash
		}
		if event.Resource != draft.ContractID || event.Actor != want.actor.ID || event.Action != "contract."+want.action || event.Result != "SUCCESS" || event.CreatedAt.IsZero() ||
			detail.ActorType != want.actor.Kind || detail.Role != want.actor.Role || detail.ContractID != draft.ContractID || detail.Version != want.version ||
			detail.From != want.from || detail.To != want.to || detail.Hash != hash || detail.Reason != want.reason {
			t.Fatalf("audit #%d: %+v %+v; want %+v", i, event, detail, want)
		}
		if want.action == "unfreeze" && (detail.PreviousVersion != old.Version || detail.Category != child.Unfreeze.Category) {
			t.Fatalf("unfreeze audit missing lineage: %+v", detail)
		}
	}
}

func TestContractWireFieldConsumers(t *testing.T) {
	design, err := os.ReadFile("../../docs/governance/a1-contract-lifecycle.md")
	if err != nil {
		t.Fatal(err)
	}
	documented := make(map[string]bool)
	for _, line := range strings.Split(string(design), "\n") {
		cells := strings.Split(line, "|")
		if len(cells) == 4 && strings.Contains(cells[2], "→") {
			documented[strings.TrimSpace(cells[1])] = true
		}
	}
	for _, tc := range []struct {
		value any
		names string
	}{
		{model.ContractDraft{}, "program_id contract_hash hashes content source_commit agent model"},
		{model.ContractRecord{}, "contract_id version organization_id program_id contract_hash hashes content source_commit agent model freeze_state validation_artifacts approval unfreeze row_version schema_version created_at updated_at"},
		{model.LifecycleApproval{}, "status contract_hash approved_by approved_at reason"},
		{model.ContractUnfreeze{}, "category text previous_version actor at"},
		{contract.ValidationArtifact{}, "section artifact_id contract_id version input_hash producer human_role session_id observed_at status failure_code evidence_uri report_uri"},
		{contract.ContractReference{}, "contract_id version hash"},
		{store.UnfreezeCommand{}, "category text contract_hash confirmed"},
		{store.ContractFork{}, "old_version new_version"},
		{store.ContractAuditDetail{}, "actor_type role contract_id version from to hash reason category previous_version"},
	} {
		t.Run(reflect.TypeOf(tc.value).Name(), func(t *testing.T) {
			var got []string
			for _, field := range reflect.VisibleFields(reflect.TypeOf(tc.value)) {
				if field.Anonymous {
					continue
				}
				name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
				if name == "" || !documented[name] {
					t.Errorf("%s has no documented producer/consumer: %q", field.Name, name)
				}
				got = append(got, name)
			}
			want := strings.Fields(tc.names)
			sort.Strings(got)
			sort.Strings(want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("wire fields %v, want %v", got, want)
			}
		})
	}
}

func TestContractHTTPRejectionsAndReview(t *testing.T) {
	client := newLifecycleClient(t)
	dev, reviewer := lifecycleUser(rbac.RoleDeveloper), lifecycleUser(rbac.RoleApprover)
	admin, viewer := lifecycleUser(rbac.RoleOrgAdmin), lifecycleUser(rbac.RoleViewer)
	platform := lifecycleMachine(contract.Platform)
	lifecycleError(t, client.request(t, "POST", lifecyclePath, viewer, "", contractfixture.Draft()), 403, "CONTRACT_FORBIDDEN")
	lifecycleError(t, client.request(t, "POST", lifecyclePath, contract.Actor{}, "", nil), 401, "UNAUTHENTICATED")
	lifecycleError(t, client.request(t, "POST", lifecyclePath, dev, "", gin.H{"freeze_state": "FROZEN"}), 400, "INVALID_REQUEST")
	draft := client.draft(t)
	path := lifecyclePath + "/" + draft.ContractID
	foreignReport, err := client.archive.Save("validation-foreign", "", artifact.ArtifactTestReport, []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	foreignResp := client.post(t, draft, "validate", dev, gin.H{"validation_artifacts": []string{foreignReport.ID}})
	missingResp := client.post(t, draft, "validate", dev, gin.H{"validation_artifacts": []string{"missing"}})
	if foreignResp.Code != 400 || missingResp.Code != 400 || foreignResp.Body.String() != missingResp.Body.String() {
		t.Fatalf("foreign/missing evidence distinguishable: %d %s / %d %s",
			foreignResp.Code, foreignResp.Body.String(), missingResp.Code, missingResp.Body.String())
	}
	if strings.Contains(foreignResp.Body.String(), foreignReport.ID) || strings.Contains(foreignResp.Body.String(), "owned") {
		t.Fatalf("evidence error leaks ownership: %s", foreignResp.Body.String())
	}
	for _, actor := range []contract.Actor{viewer, lifecycleUser(rbac.RoleAuditor), lifecycleUser(rbac.RolePerfEngineer)} {
		lifecycleError(t, client.post(t, draft, "validate", actor, nil), 403, "CONTRACT_FORBIDDEN")
	}
	foreign := admin
	foreign.Org = "another-org"
	lifecycleError(t, client.request(t, "GET", path+"/versions", foreign, "", nil), 404, "CONTRACT_NOT_FOUND")
	lifecycleError(t, client.request(t, "GET", path+"/audit", foreign, "", nil), 404, "CONTRACT_NOT_FOUND")
	lifecycleError(t, client.request(t, "GET", lifecyclePath+"/absent", viewer, "", nil), 404, "CONTRACT_NOT_FOUND")
	lifecycleError(t, client.request(t, "GET", path+"?version=1.0.2", viewer, "", nil), 404, "CONTRACT_NOT_FOUND")
	for _, tc := range []struct {
		method, suffix string
		actor          contract.Actor
	}{
		{"PUT", "draft", dev}, {"POST", "validate", dev}, {"POST", "submit-approval", platform},
		{"POST", "approve", reviewer}, {"POST", "reject", reviewer}, {"POST", "unfreeze", admin},
		{"POST", "regenerate", platform}, {"POST", "regenerated", lifecycleMachine(contract.Agent)},
	} {
		lifecycleError(t, client.request(t, tc.method, path+"/"+tc.suffix, tc.actor, "", nil), 428, "PRECONDITION_REQUIRED")
	}
	lifecycleError(t, client.request(t, "POST", path+"/validate", dev, `W/"1"`, nil), 400, "INVALID_REQUEST")
	lifecycleError(t, client.post(t, draft, "submit-approval", platform, nil), 409, "INVALID_TRANSITION")
	lifecycleError(t, client.post(t, draft, "validate", dev, gin.H{"validation_artifacts": []string{"missing"}}), 400, "VALIDATION_FAILED")
	validated := client.validate(t, draft)
	lifecycleError(t, client.post(t, draft, "validate", dev, gin.H{}), 412, "VERSION_CONFLICT")
	pending := client.submit(t, validated)
	foreignApprover := lifecycleUser(rbac.RoleApprover)
	foreignApprover.ID, foreignApprover.Org = "foreign-approver", "another-org"
	beforeForeignAudit := lifecycleBody[struct{ Items []model.AuditLog }](t, client.request(t, "GET", path+"/audit", admin, "", nil), 200)
	lifecycleError(t, client.post(t, pending, "approve", foreignApprover, review(pending, foreignApprover)), 404, "CONTRACT_NOT_FOUND")
	afterForeign := lifecycleRow(t, client.request(t, "GET", path, admin, "", nil), 200, contract.PendingApproval)
	afterForeignAudit := lifecycleBody[struct{ Items []model.AuditLog }](t, client.request(t, "GET", path+"/audit", admin, "", nil), 200)
	if afterForeign.RowVersion != pending.RowVersion || len(afterForeignAudit.Items) != len(beforeForeignAudit.Items) {
		t.Fatalf("foreign approval changed the pending row or audit: %+v %d/%d", afterForeign, len(beforeForeignAudit.Items), len(afterForeignAudit.Items))
	}
	lifecycleError(t, client.request(t, "POST", path+"/approve", reviewer, "", review(pending, reviewer)), 428, "PRECONDITION_REQUIRED")
	lifecycleError(t, client.post(t, pending, "approve", dev, review(pending, dev)), 403, "CONTRACT_FORBIDDEN")
	lifecycleError(t, client.post(t, pending, "approve", reviewer, review(pending, admin)), 403, "CONTRACT_FORBIDDEN")
	wrong := review(pending, reviewer)
	wrong["contract_hash"] = "obsolete"
	lifecycleError(t, client.post(t, pending, "approve", reviewer, wrong), 409, "STALE_CONTRACT_HASH")
	lifecycleError(t, client.post(t, pending, "reject", reviewer, gin.H{"reason": "   "}), 400, "INVALID_REQUEST")
	rejected := lifecycleRow(t, client.post(t, pending, "reject", reviewer, gin.H{"reason": "correct rollback probe"}), 200, contract.Draft)
	if rejected.Approval == nil || rejected.Approval.Status != "REJECTED" || rejected.Approval.ApprovedBy != reviewer.ID || len(rejected.ValidationArtifacts) != 10 {
		t.Fatalf("lost review or evidence: %+v", rejected)
	}
	fixed := contractfixture.Draft()
	fixed.Content["rollback"] = json.RawMessage(`{"probe":"restore-and-check-health"}`)
	edited := lifecycleRow(t, client.request(t, "PUT", path+"/draft", dev, fmt.Sprint(rejected.RowVersion), fixed), 200, contract.Draft)
	if edited.ContractHash == rejected.ContractHash || len(edited.ValidationArtifacts) != 0 {
		t.Fatalf("edit kept obsolete evidence/hash: %+v", edited)
	}
	pending = client.submit(t, client.validate(t, edited))
	frozen := lifecycleRow(t, client.post(t, pending, "approve", reviewer, review(pending, reviewer)), 200, contract.Frozen)
	for _, actor := range []contract.Actor{
		dev, reviewer, viewer, platform, lifecycleMachine(contract.Model), lifecycleMachine(contract.Agent),
		lifecycleMachine("TASK"), lifecycleMachine("META_OPTIMIZER"),
		{Kind: contract.Agent, ID: "impersonator", Role: rbac.RoleOrgAdmin, Org: admin.Org},
	} {
		lifecycleError(t, client.post(t, frozen, "unfreeze", actor, unfreezeBody(frozen)), 403, "UNFREEZE_FORBIDDEN")
	}
	lifecycleError(t, client.post(t, frozen, "unfreeze", foreign, unfreezeBody(frozen)), 404, "CONTRACT_NOT_FOUND")
	lifecycleError(t, client.request(t, "PUT", path+"/draft", dev, fmt.Sprint(frozen.RowVersion), fixed), 409, "CONTRACT_IMMUTABLE")
	lifecycleError(t, client.request(t, "POST", path+"/unfreeze", admin, "", unfreezeBody(frozen)), 428, "PRECONDITION_REQUIRED")
	lifecycleError(t, client.request(t, "POST", path+"/unfreeze", admin, "10000", unfreezeBody(frozen)), 412, "VERSION_CONFLICT")
	body := unfreezeBody(frozen)
	body["category"] = "OTHER"
	body["text"] = strings.Repeat("因", 29)
	lifecycleError(t, client.post(t, frozen, "unfreeze", admin, body), 400, "UNFREEZE_REASON_INVALID")
	body = unfreezeBody(frozen)
	body["confirmed"] = false
	lifecycleError(t, client.post(t, frozen, "unfreeze", admin, body), 400, "INVALID_REQUEST")
	body = unfreezeBody(frozen)
	body["contract_hash"] = "obsolete"
	lifecycleError(t, client.post(t, frozen, "unfreeze", admin, body), 409, "STALE_CONTRACT_HASH")
	body = unfreezeBody(frozen)
	body["actor_type"] = "HUMAN"
	lifecycleError(t, client.post(t, frozen, "unfreeze", admin, body), 400, "INVALID_REQUEST")
	// A signed A1 service credential is unusable in the ordinary login group.
	w := client.request(t, "GET", "/api/v1/projects", platform, "", nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("service token escaped its signing domain: %d %s", w.Code, w.Body.String())
	}
	fork := lifecycleBody[store.ContractFork](t, client.post(t, frozen, "unfreeze", admin, unfreezeBody(frozen)), 201)
	lifecycleError(t, client.post(t, fork.NewVersion, "regenerate", admin, nil), 403, "CONTRACT_FORBIDDEN")
	regen := lifecycleRow(t, client.post(t, fork.NewVersion, "regenerate", platform, nil), 200, contract.Regenerating)
	// Hash is still that of the seed, but the old version's reports cannot validate the new row.
	oldIDs := contractfixture.Reports(t, client.archive, frozen, nil)
	lifecycleError(t, client.post(t, regen, "validate", platform, gin.H{"validation_artifacts": oldIDs}), 400, "VALIDATION_FAILED")
	final := client.validate(t, regen)
	if final.Version != "1.0.1" || final.Approval != nil {
		t.Fatalf("direct regeneration validation: %+v", final)
	}
	events := lifecycleBody[struct{ Items []model.AuditLog }](t, client.request(t, "GET", path+"/audit", admin, "", nil), 200)
	var rejections int
	for _, event := range events.Items {
		if event.Action == "contract.reject" {
			rejections++
			var detail store.ContractAuditDetail
			if err := json.Unmarshal([]byte(event.Detail), &detail); err != nil {
				t.Fatal(err)
			}
			if event.Actor != reviewer.ID || detail.Reason != "correct rollback probe" || detail.Version != "1.0.0" || detail.Hash != rejected.ContractHash {
				t.Fatalf("historical review lost: %+v", event)
			}
		}
	}
	if rejections != 1 {
		t.Fatalf("expected one preserved rejection, got %d", rejections)
	}
}

func TestContractConcurrentApprovalHTTP(t *testing.T) {
	client := newLifecycleClient(t)
	pending := client.submit(t, client.validate(t, client.draft(t)))
	results := make(chan *httptest.ResponseRecorder, 2)
	start := make(chan struct{})
	for _, role := range []string{rbac.RoleApprover, rbac.RoleProjectOwner} {
		person := lifecycleUser(role)
		req := client.newRequest(t, "POST", lifecyclePath+"/"+pending.ContractID+"/approve", person,
			fmt.Sprintf(`"%d"`, pending.RowVersion), review(pending, person))
		go func() {
			<-start
			w := httptest.NewRecorder()
			client.router.ServeHTTP(w, req)
			results <- w
		}()
	}
	close(start)
	winner, loser := <-results, <-results
	if loser.Code == 200 {
		winner, loser = loser, winner
	}
	row := lifecycleRow(t, winner, 200, contract.Frozen)
	lifecycleError(t, loser, 412, "VERSION_CONFLICT")
	events := lifecycleBody[struct{ Items []model.AuditLog }](t,
		client.request(t, "GET", lifecyclePath+"/"+pending.ContractID+"/audit", lifecycleUser(rbac.RoleAuditor), "", nil), 200)
	if len(events.Items) != 4 || row.Approval == nil || events.Items[3].Actor != row.Approval.ApprovedBy || events.Items[3].Action != "contract.approve" {
		t.Fatalf("concurrent approval lost or duplicated review: %+v %+v", row, events)
	}
}

func TestContractInvalidEvidenceJSONReturns400(t *testing.T) {
	client := newLifecycleClient(t)
	dev := lifecycleUser(rbac.RoleDeveloper)
	draft := client.draft(t)
	for _, section := range []string{"program_profile", "topology"} {
		t.Run(section, func(t *testing.T) {
			invalid, err := client.archive.Save(
				contract.ValidationEvidenceNamespace(draft.ContractID, draft.Version, section, draft.ContractHash),
				"", artifact.ArtifactMetrics, []byte("{invalid"))
			if err != nil {
				t.Fatal(err)
			}
			ids := contractfixture.Reports(t, client.archive, draft, func(a *contract.ValidationArtifact) {
				if a.Section == section {
					a.EvidenceURI = "artifact://" + invalid.ID + "/sha256:" + invalid.Hash
				}
			})
			res := client.post(t, draft, "validate", dev, gin.H{"validation_artifacts": ids})
			if res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), "VALIDATION_FAILED") ||
				strings.Contains(res.Body.String(), "CONTRACT_STORE_ERROR") {
				t.Fatalf("invalid JSON evidence mapped to %d %s", res.Code, res.Body.String())
			}
		})
	}
}
