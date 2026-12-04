/*
Copyright © 2026 Google LLC

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/GoogleCloudPlatform/generative-ai/search/gemini-enterprise/group-licensing/internal/config"
	"github.com/GoogleCloudPlatform/generative-ai/search/gemini-enterprise/group-licensing/internal/models"
	"github.com/GoogleCloudPlatform/generative-ai/search/gemini-enterprise/group-licensing/internal/models/dto"
)

// --- self-contained test helpers (independent of joiner_test.go and gc_test.go) ---

const (
	reconcileBillingAccount    = "ABCDE-12345-FGHIJ"
	reconcileTestProjectNumber = "987654321"
)

var reconcileFixedNow = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func reconcileBoolPtr(v bool) *bool { return &v }

func reconcileStrPtr(v string) *string { return &v }

func reconcileTestConfig(thresholdDays int, projects map[string]config.ProjectConfig) *config.EntitlementConfig {
	return &config.EntitlementConfig{
		BillingAccountID: reconcileBillingAccount,
		Projects:         projects,
		Settings: config.Settings{
			StalenessThresholdDays: thresholdDays,
		},
	}
}

func reconcileNewTestService(idp *MockIdpClient, geminiClient *MockGeminiClient, rm *MockResourceManagerClient) *ReconcileService {
	svc := NewReconcileService(idp, geminiClient, rm)
	svc.nowFunc = func() time.Time { return reconcileFixedNow }
	return svc
}

func reconcilePoolPath(projNum string, loc models.Location, id string) string {
	return fmt.Sprintf("projects/%s/locations/%s/licenseConfigs/%s", projNum, loc, id)
}

func reconcileAutoIndex(projNum string, loc models.Location) models.LicenseConfigIndex {
	return models.LicenseConfigIndex{
		{SKU: models.SKUSearchAndAssistant, ProjectNumber: projNum, Location: loc}: {
			{Path: reconcilePoolPath(projNum, loc, "plus-pool-1"), SKU: models.SKUSearchAndAssistant, AllocatedCount: 100},
		},
		{SKU: models.SKUEnterprise, ProjectNumber: projNum, Location: loc}: {
			{Path: reconcilePoolPath(projNum, loc, "ent-pool-1"), SKU: models.SKUEnterprise, AllocatedCount: 100},
			{Path: reconcilePoolPath(projNum, loc, "ent-pool-2"), SKU: models.SKUEnterprise, AllocatedCount: 100},
		},
		{SKU: models.SKUGeminiBusiness, ProjectNumber: projNum, Location: loc}: {
			{Path: reconcilePoolPath(projNum, loc, "biz-pool-1"), SKU: models.SKUGeminiBusiness, AllocatedCount: 100},
		},
		{SKU: models.SKUFrontlineWorker, ProjectNumber: projNum, Location: loc}: {
			{Path: reconcilePoolPath(projNum, loc, "fl-pool-1"), SKU: models.SKUFrontlineWorker, AllocatedCount: 100},
		},
	}
}

// reconcileCaptureLogs replaces slog.Default() with a JSON buffer handler at
// minLevel for the duration of t, restoring the previous default in t.Cleanup.
// Tests using this helper must not call t.Parallel().
func reconcileCaptureLogs(t *testing.T, minLevel slog.Level) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	handler := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: minLevel})
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() {
		slog.SetDefault(prev)
	})
	return &buf
}

func reconcileParseLogLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	raw := strings.TrimSpace(buf.String())
	if raw == "" {
		return nil
	}
	lines := strings.Split(raw, "\n")
	records := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		var m map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &m), "invalid JSON log line: %s", line)
		records = append(records, m)
	}
	return records
}

// --- 1-4: Staleness and grants ---

func TestReconcileService_StaleAssignedLicenseRevoked_ManagedAndUnmanaged_NotRegranted(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID     = "proj-stale-both"
		group         = "ent@example.com"
		staleManaged  = "stale-managed@example.com"
		staleFallback = "stale-fallback@example.com"
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	managedPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
	unmanagedPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "fl-pool-1")

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	// staleManaged is still in the entitled group, yet must be revoked and NOT re-granted in this run.
	idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{
		{Email: staleManaged, Type: models.MemberTypeUser},
	}, "", nil)

	staleTime := reconcileFixedNow.AddDate(0, 0, -45)
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: staleManaged, LicenseConfigPath: managedPath, State: models.LicenseStateAssigned, LastLoginTime: staleTime},
		{UserEmail: staleFallback, LicenseConfigPath: unmanagedPath, State: models.LicenseStateAssigned, LastLoginTime: staleTime},
	}, "", nil)

	var revokedUpdates []models.LicenseUpdate
	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.Anything).
		Run(func(args mock.Arguments) {
			revokedUpdates = append(revokedUpdates, args.Get(3).([]models.LicenseUpdate)...)
		}).
		Return(nil).Once()

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, 2, resp.UsersEvaluated)
	assert.Equal(t, 2, resp.LicensesRevoked)
	assert.Equal(t, 2, resp.LicensesRevokedStale)
	assert.Equal(t, 0, resp.LicensesRevokedUnentitled)
	assert.Equal(t, 0, resp.LicensesGranted)
	require.Len(t, revokedUpdates, 2)
	for _, u := range revokedUpdates {
		assert.Equal(t, models.LicenseActionRevoke, u.Action)
	}

	idp.AssertNotCalled(t, "HasMember")
	geminiClient.AssertExpectations(t)
	idp.AssertExpectations(t)
}

func TestReconcileService_EntitledUserWithoutAssignedLicense(t *testing.T) {
	tests := []struct {
		name               string
		idpEmail           string
		existingLicenses   []models.UserLicense
		wantGranted        int
		wantHeldBack       int
		wantGrantedEmail   string
		wantBatchCallCount int
	}{
		{
			name:     "held back when existing non-assigned record is stale",
			idpEmail: "stale-revoked@example.com",
			existingLicenses: []models.UserLicense{
				{
					UserEmail:     "stale-revoked@example.com",
					State:         models.LicenseStateRevoked,
					LastLoginTime: reconcileFixedNow.AddDate(0, 0, -40),
				},
			},
			wantGranted:        0,
			wantHeldBack:       1,
			wantBatchCallCount: 0,
		},
		{
			name:     "granted with stored UserPrincipal when non-assigned record is not stale",
			idpEmail: "returning.stored@example.com",
			existingLicenses: []models.UserLicense{
				{
					UserEmail:     "Returning.Stored@Example.COM",
					State:         models.LicenseStateRevoked,
					LastLoginTime: reconcileFixedNow.AddDate(0, 0, -1),
				},
			},
			wantGranted:        1,
			wantHeldBack:       0,
			wantGrantedEmail:   "Returning.Stored@Example.COM",
			wantBatchCallCount: 1,
		},
		{
			name:               "granted with Cloud Identity address when no record exists",
			idpEmail:           "BrandNew.User@Example.COM",
			existingLicenses:   nil,
			wantGranted:        1,
			wantHeldBack:       0,
			wantGrantedEmail:   "BrandNew.User@Example.COM",
			wantBatchCallCount: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			idp := new(MockIdpClient)
			geminiClient := new(MockGeminiClient)
			rm := new(MockResourceManagerClient)

			const (
				projectID = "proj-no-assigned"
				group     = "grp@example.com"
			)

			idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
			geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
			rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
			idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{
				{Email: tc.idpEmail, Type: models.MemberTypeUser},
			}, "", nil)
			geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").
				Return(tc.existingLicenses, "", nil)

			var captured []models.LicenseUpdate
			if tc.wantBatchCallCount > 0 {
				geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.Anything).
					Run(func(args mock.Arguments) {
						captured = append(captured, args.Get(3).([]models.LicenseUpdate)...)
					}).
					Return(nil).Once()
			}

			cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
				projectID: {
					{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
				},
			})

			svc := reconcileNewTestService(idp, geminiClient, rm)
			resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

			require.NoError(t, err)
			assert.Equal(t, tc.wantGranted, resp.LicensesGranted)
			assert.Equal(t, tc.wantHeldBack, resp.LicensesHeldBackStale)
			assert.Equal(t, 0, resp.UsersEvaluated, "non-assigned records must not increment UsersEvaluated")
			geminiClient.AssertNumberOfCalls(t, "BatchUpdateUserLicenses", tc.wantBatchCallCount)
			if tc.wantGrantedEmail != "" {
				require.Len(t, captured, 1)
				assert.Equal(t, tc.wantGrantedEmail, captured[0].UserEmail)
				assert.Equal(t, models.LicenseActionGrant, captured[0].Action)
			}
		})
	}
}

func TestReconcileService_StalenessThresholdZero_DisablesStaleness(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID = "proj-zero-threshold"
		group     = "grp@example.com"
		assigned  = "old-assigned@example.com"
		revoked   = "old-revoked@example.com"
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{
		{Email: assigned, Type: models.MemberTypeUser},
		{Email: revoked, Type: models.MemberTypeUser},
	}, "", nil)

	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		// Both LastLoginTime and AssignmentTime zero — would be stale if threshold > 0.
		{UserEmail: assigned, LicenseConfigPath: entPath, State: models.LicenseStateAssigned},
		{UserEmail: revoked, State: models.LicenseStateRevoked, LastLoginTime: reconcileFixedNow.AddDate(-2, 0, 0)},
	}, "", nil)

	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
		{UserEmail: revoked, SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: entPath, Action: models.LicenseActionGrant},
	}).Return(nil).Once()

	cfg := reconcileTestConfig(0, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, 0, resp.LicensesRevoked)
	assert.Equal(t, 1, resp.LicensesUnchanged)
	assert.Equal(t, 1, resp.LicensesGranted)
	assert.Equal(t, 0, resp.LicensesHeldBackStale)
	geminiClient.AssertExpectations(t)
}

func TestReconcileIsStale_ClockRules(t *testing.T) {
	now := reconcileFixedNow
	tests := []struct {
		name          string
		license       models.UserLicense
		thresholdDays int
		wantStale     bool
	}{
		{
			name:          "recent login is not stale",
			license:       models.UserLicense{LastLoginTime: now.AddDate(0, 0, -10)},
			thresholdDays: 30,
			wantStale:     false,
		},
		{
			name:          "exact boundary login is not stale",
			license:       models.UserLicense{LastLoginTime: now.AddDate(0, 0, -30)},
			thresholdDays: 30,
			wantStale:     false,
		},
		{
			name:          "old login is stale",
			license:       models.UserLicense{LastLoginTime: now.AddDate(0, 0, -31)},
			thresholdDays: 30,
			wantStale:     true,
		},
		{
			name:          "no login with recent createTime is not stale",
			license:       models.UserLicense{AssignmentTime: now.AddDate(0, 0, -5)},
			thresholdDays: 30,
			wantStale:     false,
		},
		{
			name:          "no login with old createTime is stale",
			license:       models.UserLicense{AssignmentTime: now.AddDate(0, 0, -45)},
			thresholdDays: 30,
			wantStale:     true,
		},
		{
			name:          "no login and absent createTime is stale",
			license:       models.UserLicense{},
			thresholdDays: 30,
			wantStale:     true,
		},
		{
			name:          "threshold 0 is never stale even with absent timestamps",
			license:       models.UserLicense{},
			thresholdDays: 0,
			wantStale:     false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.wantStale, reconcileIsStale(tc.license, tc.thresholdDays, now))
		})
	}
}

// --- 5-7: No-op rule and matching ---

func TestReconcileService_NoOpRule_SecondPoolAndSecondRun(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID = "proj-noop"
		group     = "ent@example.com"
		userPool1 = "u1@example.com"
		userPool2 = "u2@example.com"
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	pool1 := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
	pool2 := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-2")

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{
		{Email: userPool1, Type: models.MemberTypeUser},
		{Email: userPool2, Type: models.MemberTypeUser},
	}, "", nil)
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: userPool1, LicenseConfigPath: pool1, State: models.LicenseStateAssigned, LastLoginTime: reconcileFixedNow.AddDate(0, 0, -2)},
		{UserEmail: userPool2, LicenseConfigPath: pool2, State: models.LicenseStateAssigned, LastLoginTime: reconcileFixedNow.AddDate(0, 0, -2)},
	}, "", nil)

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)

	// First run: both users already seated (one in pool 2) -> zero writes.
	resp1, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})
	require.NoError(t, err)
	assert.Equal(t, 2, resp1.LicensesUnchanged)
	assert.Equal(t, 0, resp1.LicensesGranted)
	assert.Equal(t, 0, resp1.LicensesUpgraded)
	assert.Equal(t, 0, resp1.LicensesDowngraded)

	// Second run with unchanged state: still zero writes.
	resp2, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})
	require.NoError(t, err)
	assert.Equal(t, 2, resp2.LicensesUnchanged)

	geminiClient.AssertNotCalled(t, "BatchUpdateUserLicenses")
	idp.AssertNotCalled(t, "HasMember")
}

func TestReconcileService_CaseInsensitiveAndWhitespaceMatching(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID = "proj-case"
		cfgGroup  = "  Eng-Team@Example.COM  "
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, cfgGroup, "").Return([]models.Member{
		{Email: "  Alice.Smith@Example.COM ", Type: models.MemberTypeUser},
	}, "", nil)
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: "alice.smith@example.com", LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: reconcileFixedNow.AddDate(0, 0, -1)},
	}, "", nil)

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{cfgGroup}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, 1, resp.LicensesUnchanged)
	assert.Equal(t, 0, resp.LicensesGranted)
	geminiClient.AssertNotCalled(t, "BatchUpdateUserLicenses")
	idp.AssertNotCalled(t, "HasMember")
}

func TestReconcileService_PoolMatching_ProjectIDVsNumberAndUnparseable(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID         = "my-human-project"
		group             = "ent@example.com"
		userProjIDPath    = "proj-id-path@example.com"
		userBadPathMember = "bad-path-member@example.com"
		userBadPathOther  = "bad-path-other@example.com"
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	// Index stores numeric project number, while ListUserLicenses returns human project ID.
	pathWithProjectID := reconcilePoolPath(projectID, models.LocationGlobal, "ent-pool-1")
	expectedEntPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{
		{Email: userProjIDPath, Type: models.MemberTypeUser},
		{Email: userBadPathMember, Type: models.MemberTypeUser},
	}, "", nil)

	recent := reconcileFixedNow.AddDate(0, 0, -3)
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: userProjIDPath, LicenseConfigPath: pathWithProjectID, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: userBadPathMember, LicenseConfigPath: "not/a/valid/path", State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: userBadPathOther, LicenseConfigPath: "malformed", State: models.LicenseStateAssigned, LastLoginTime: recent},
	}, "", nil)

	// userProjIDPath -> already correct (no write);
	// userBadPathMember -> unparseable (unknown/unmanaged) + entitled -> upgraded;
	// userBadPathOther -> unparseable (unmanaged) + non-member -> left alone (Row 6).
	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
		{UserEmail: userBadPathMember, SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: expectedEntPath, Action: models.LicenseActionGrant},
	}).Return(nil).Once()

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, 3, resp.UsersEvaluated)
	assert.Equal(t, 2, resp.LicensesUnchanged)
	assert.Equal(t, 1, resp.LicensesUpgraded)
	assert.Equal(t, 0, resp.LicensesRevoked)
	idp.AssertNotCalled(t, "HasMember")
	geminiClient.AssertExpectations(t)
}

// --- 8-14: Membership & tier-aware HasMember fallback ---

func TestReconcileService_CacheMissManagedPool_HasMemberOutcomes(t *testing.T) {
	tests := []struct {
		name                 string
		userEmail            string
		hasMemberResult      bool
		hasMemberErr         error
		wantRevokedUnent     int
		wantUnchanged        int
		wantWarnProblematic  bool
		wantBatchRevokeCalls int
	}{
		{
			name:                 "false for all groups revokes as unentitled",
			userEmail:            "departed@example.com",
			hasMemberResult:      false,
			wantRevokedUnent:     1,
			wantUnchanged:        0,
			wantBatchRevokeCalls: 1,
		},
		{
			name:                 "true for held tier keeps unchanged",
			userEmail:            "alias@example.com",
			hasMemberResult:      true,
			wantRevokedUnent:     0,
			wantUnchanged:        1,
			wantBatchRevokeCalls: 0,
		},
		{
			name:                 "ErrInvalidMemberKey skips user with WARN and does not increment unchanged",
			userEmail:            "bad@@example.com",
			hasMemberErr:         fmt.Errorf("%w: %w", models.ErrMembershipCheckFailed, models.ErrInvalidMemberKey),
			wantRevokedUnent:     0,
			wantUnchanged:        0,
			wantWarnProblematic:  true,
			wantBatchRevokeCalls: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logBuf := reconcileCaptureLogs(t, slog.LevelWarn)

			ctx := context.Background()
			idp := new(MockIdpClient)
			geminiClient := new(MockGeminiClient)
			rm := new(MockResourceManagerClient)

			const (
				projectID = "proj-row5"
				group     = "ent@example.com"
			)

			idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
			entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")

			geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
			rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
			idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{}, "", nil)
			geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
				{UserEmail: tc.userEmail, LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: reconcileFixedNow.AddDate(0, 0, -1)},
			}, "", nil)
			idp.On("HasMember", mock.Anything, group, tc.userEmail).Return(tc.hasMemberResult, tc.hasMemberErr).Once()

			if tc.wantBatchRevokeCalls > 0 {
				geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
					{UserEmail: tc.userEmail, LicenseConfigPath: entPath, Action: models.LicenseActionRevoke},
				}).Return(nil).Once()
			}

			cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
				projectID: {
					{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
				},
			})

			svc := reconcileNewTestService(idp, geminiClient, rm)
			resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

			require.NoError(t, err)
			assert.Equal(t, 1, resp.UsersEvaluated)
			assert.Equal(t, tc.wantRevokedUnent, resp.LicensesRevokedUnentitled)
			assert.Equal(t, tc.wantRevokedUnent, resp.LicensesRevoked)
			assert.Equal(t, tc.wantUnchanged, resp.LicensesUnchanged)
			geminiClient.AssertNumberOfCalls(t, "BatchUpdateUserLicenses", tc.wantBatchRevokeCalls)

			if tc.wantWarnProblematic {
				records := reconcileParseLogLines(t, logBuf)
				require.NotEmpty(t, records)
				assert.Equal(t, tc.userEmail, records[0]["problematic_username"])
			}
		})
	}
}

func TestReconcileService_CacheMissManagedHigherTier_ReTiersToLowerTier(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID = "proj-row5-retier"
		groupPlus = "plus@example.com"
		groupBiz  = "biz@example.com"
		userEmail = "alias-moved@example.com"
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	plusPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "plus-pool-1")
	bizPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "biz-pool-1")

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, groupPlus, "").Return([]models.Member{}, "", nil)
	idp.On("ListMembers", mock.Anything, groupBiz, "").Return([]models.Member{}, "", nil)

	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: userEmail, LicenseConfigPath: plusPath, State: models.LicenseStateAssigned, LastLoginTime: reconcileFixedNow.AddDate(0, 0, -2)},
	}, "", nil)

	// Priority order: rank 13 (groupPlus) checked first -> false; rank 9 (groupBiz) -> true.
	idp.On("HasMember", mock.Anything, groupPlus, userEmail).Return(false, nil).Once()
	idp.On("HasMember", mock.Anything, groupBiz, userEmail).Return(true, nil).Once()

	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
		{UserEmail: userEmail, SKU: models.SKUGeminiBusiness, Location: models.LocationGlobal, LicenseConfigPath: bizPath, Action: models.LicenseActionGrant},
	}).Return(nil).Once()

	// Intentionally list lower tier first in config to confirm priority-order sorting.
	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUGeminiBusiness, Location: models.LocationGlobal, Groups: []string{groupBiz}},
			{SubscriptionTier: models.SKUSearchAndAssistant, Location: models.LocationGlobal, Groups: []string{groupPlus}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, 1, resp.LicensesDowngraded)
	assert.Equal(t, 0, resp.LicensesRevoked)
	assert.Equal(t, 0, resp.LicensesUnchanged)
	idp.AssertExpectations(t)
	geminiClient.AssertExpectations(t)
}

func TestReconcileService_UnmanagedPool_NonMemberLeftAlone_EntitledUserUpgraded(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID       = "proj-unmanaged"
		groupEnt        = "ent@example.com"
		fallbackNonMem  = "fallback-only@example.com"
		fallbackEntUser = "promoted@example.com"
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
	flPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "fl-pool-1") // unconfigured -> unmanaged

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, groupEnt, "").Return([]models.Member{
		{Email: fallbackEntUser, Type: models.MemberTypeUser},
		{Email: "nested-subgroup@example.com", Type: models.MemberTypeGroup}, // non-USER ignored
	}, "", nil)

	recent := reconcileFixedNow.AddDate(0, 0, -2)
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: fallbackNonMem, LicenseConfigPath: flPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: fallbackEntUser, LicenseConfigPath: flPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
	}, "", nil)

	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
		{UserEmail: fallbackEntUser, SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: entPath, Action: models.LicenseActionGrant},
	}).Return(nil).Once()

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{groupEnt}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, 2, resp.UsersEvaluated)
	assert.Equal(t, 1, resp.LicensesUnchanged)
	assert.Equal(t, 1, resp.LicensesUpgraded)
	assert.Equal(t, 0, resp.LicensesGranted)
	assert.Equal(t, 0, resp.LicensesRevoked)
	idp.AssertNotCalled(t, "HasMember")
	geminiClient.AssertExpectations(t)
}

func TestReconcileService_SharedGroupAcrossProjectsAndLocations_ListedOnce(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		proj1       = "proj-alpha"
		proj2       = "proj-beta"
		projNum1    = "111111"
		projNum2    = "222222"
		sharedGroup = "shared@example.com"
		sharedUpper = "SHARED@EXAMPLE.COM"
		extraGroup  = "extra@example.com"
		userEmail   = "member@example.com"
	)

	idx := models.LicenseConfigIndex{
		{SKU: models.SKUEnterprise, ProjectNumber: projNum1, Location: models.LocationGlobal}: {
			{Path: reconcilePoolPath(projNum1, models.LocationGlobal, "p1-g"), SKU: models.SKUEnterprise, AllocatedCount: 10},
		},
		{SKU: models.SKUEnterprise, ProjectNumber: projNum1, Location: models.LocationUS}: {
			{Path: reconcilePoolPath(projNum1, models.LocationUS, "p1-us"), SKU: models.SKUEnterprise, AllocatedCount: 10},
		},
		{SKU: models.SKUEnterprise, ProjectNumber: projNum2, Location: models.LocationGlobal}: {
			{Path: reconcilePoolPath(projNum2, models.LocationGlobal, "p2-g"), SKU: models.SKUEnterprise, AllocatedCount: 10},
		},
	}

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, proj1).Return(projNum1, nil)
	rm.On("ResolveProjectNumber", mock.Anything, proj2).Return(projNum2, nil)

	// Shared group must be listed exactly once across both projects and locations.
	idp.On("ListMembers", mock.Anything, mock.MatchedBy(func(g string) bool {
		return strings.EqualFold(strings.TrimSpace(g), sharedGroup)
	}), "").Return([]models.Member{
		{Email: userEmail, Type: models.MemberTypeUser},
	}, "", nil).Once()
	idp.On("ListMembers", mock.Anything, extraGroup, "").Return([]models.Member{}, "", nil).Once()

	recent := reconcileFixedNow.AddDate(0, 0, -1)
	geminiClient.On("ListUserLicenses", mock.Anything, proj1, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: userEmail, LicenseConfigPath: reconcilePoolPath(projNum1, models.LocationGlobal, "p1-g"), State: models.LicenseStateAssigned, LastLoginTime: recent},
	}, "", nil)
	geminiClient.On("ListUserLicenses", mock.Anything, proj1, models.LocationUS, "").Return([]models.UserLicense{
		{UserEmail: userEmail, LicenseConfigPath: reconcilePoolPath(projNum1, models.LocationUS, "p1-us"), State: models.LicenseStateAssigned, LastLoginTime: recent},
	}, "", nil)
	geminiClient.On("ListUserLicenses", mock.Anything, proj2, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: userEmail, LicenseConfigPath: reconcilePoolPath(projNum2, models.LocationGlobal, "p2-g"), State: models.LicenseStateAssigned, LastLoginTime: recent},
	}, "", nil)

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		proj1: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{sharedGroup, extraGroup}},
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationUS, Groups: []string{sharedUpper}},
		},
		proj2: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{sharedUpper}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, 4, resp.GroupsProcessed, "per-project group counts sum across all configured groups (3 in proj1 + 1 in proj2)")
	assert.Equal(t, 3, resp.LicensesUnchanged)
	idp.AssertNumberOfCalls(t, "ListMembers", 2)
	geminiClient.AssertNotCalled(t, "BatchUpdateUserLicenses")
}

func TestReconcileService_MultiPageGroupAndLicenseListings(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID = "proj-multipage"
		group     = "big@example.com"
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)

	// 2 pages of group members.
	idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{
		{Email: "u1@example.com", Type: models.MemberTypeUser},
	}, "m-tok-2", nil).Once()
	idp.On("ListMembers", mock.Anything, group, "m-tok-2").Return([]models.Member{
		{Email: "u2@example.com", Type: models.MemberTypeUser},
		{Email: "u3@example.com", Type: models.MemberTypeUser},
	}, "", nil).Once()

	// 2 pages of user licenses: u1 is assigned on page 1, u2 is assigned on page 2, u3 has no record -> granted.
	recent := reconcileFixedNow.AddDate(0, 0, -2)
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: "u1@example.com", LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
	}, "l-tok-2", nil).Once()
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "l-tok-2").Return([]models.UserLicense{
		{UserEmail: "u2@example.com", LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
	}, "", nil).Once()

	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
		{UserEmail: "u3@example.com", SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: entPath, Action: models.LicenseActionGrant},
	}).Return(nil).Once()

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, 2, resp.LicensesUnchanged)
	assert.Equal(t, 1, resp.LicensesGranted)
	idp.AssertNumberOfCalls(t, "ListMembers", 2)
	geminiClient.AssertNumberOfCalls(t, "ListUserLicenses", 2)
	geminiClient.AssertExpectations(t)
}

// --- 15-22: Moves & batching ---

func TestReconcileService_CachedDowngrade_MultiTierConfirmation(t *testing.T) {
	tests := []struct {
		name               string
		hasMemberPlus      bool
		hasMemberPlusErr   error
		hasMemberEnt       bool
		wantCheckEnt       bool
		wantDowngraded     int
		wantUnchanged      int
		wantTargetPoolID   string
		wantWarnProblemKey bool
	}{
		{
			name:           "HasMember true on held tier cancels downgrade",
			hasMemberPlus:  true,
			wantCheckEnt:   false,
			wantDowngraded: 0,
			wantUnchanged:  1,
		},
		{
			name:             "HasMember false on held tier and true on intermediate tier retargets to intermediate",
			hasMemberPlus:    false,
			hasMemberEnt:     true,
			wantCheckEnt:     true,
			wantDowngraded:   1,
			wantUnchanged:    0,
			wantTargetPoolID: "ent-pool-1",
		},
		{
			name:             "HasMember false on all tiers above cached target confirms downgrade to cached target",
			hasMemberPlus:    false,
			hasMemberEnt:     false,
			wantCheckEnt:     true,
			wantDowngraded:   1,
			wantUnchanged:    0,
			wantTargetPoolID: "biz-pool-1",
		},
		{
			name:               "ErrInvalidMemberKey skips downgrade with WARN",
			hasMemberPlusErr:   fmt.Errorf("%w: %w", models.ErrMembershipCheckFailed, models.ErrInvalidMemberKey),
			wantCheckEnt:       false,
			wantDowngraded:     0,
			wantUnchanged:      0,
			wantWarnProblemKey: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logBuf := reconcileCaptureLogs(t, slog.LevelWarn)

			ctx := context.Background()
			idp := new(MockIdpClient)
			geminiClient := new(MockGeminiClient)
			rm := new(MockResourceManagerClient)

			const (
				projectID = "proj-downgrade-o1"
				groupPlus = "plus@example.com"
				groupEnt  = "ent@example.com"
				groupBiz  = "biz@example.com"
				userEmail = "user@example.com"
			)

			idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
			plusPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "plus-pool-1")

			geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
			rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
			// Cache only sees user in groupBiz (rank 9), while user holds Plus (rank 13).
			idp.On("ListMembers", mock.Anything, groupPlus, "").Return([]models.Member{}, "", nil)
			idp.On("ListMembers", mock.Anything, groupEnt, "").Return([]models.Member{}, "", nil)
			idp.On("ListMembers", mock.Anything, groupBiz, "").Return([]models.Member{
				{Email: userEmail, Type: models.MemberTypeUser},
			}, "", nil)

			geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
				{UserEmail: userEmail, LicenseConfigPath: plusPath, State: models.LicenseStateAssigned, LastLoginTime: reconcileFixedNow.AddDate(0, 0, -2)},
			}, "", nil)

			idp.On("HasMember", mock.Anything, groupPlus, userEmail).Return(tc.hasMemberPlus, tc.hasMemberPlusErr).Once()
			if tc.wantCheckEnt {
				idp.On("HasMember", mock.Anything, groupEnt, userEmail).Return(tc.hasMemberEnt, nil).Once()
			}

			var captured []models.LicenseUpdate
			if tc.wantDowngraded > 0 {
				geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.Anything).
					Run(func(args mock.Arguments) {
						captured = append(captured, args.Get(3).([]models.LicenseUpdate)...)
					}).Return(nil).Once()
			}

			cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
				projectID: {
					{SubscriptionTier: models.SKUGeminiBusiness, Location: models.LocationGlobal, Groups: []string{groupBiz}},
					{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{groupEnt}},
					{SubscriptionTier: models.SKUSearchAndAssistant, Location: models.LocationGlobal, Groups: []string{groupPlus}},
				},
			})

			svc := reconcileNewTestService(idp, geminiClient, rm)
			resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

			require.NoError(t, err)
			assert.Equal(t, tc.wantDowngraded, resp.LicensesDowngraded)
			assert.Equal(t, tc.wantUnchanged, resp.LicensesUnchanged)
			if tc.wantTargetPoolID != "" {
				require.Len(t, captured, 1)
				assert.Equal(t, reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, tc.wantTargetPoolID), captured[0].LicenseConfigPath)
			} else {
				geminiClient.AssertNotCalled(t, "BatchUpdateUserLicenses")
			}
			if tc.wantWarnProblemKey {
				records := reconcileParseLogLines(t, logBuf)
				require.NotEmpty(t, records)
				assert.Equal(t, userEmail, records[0]["problematic_username"])
			}
			idp.AssertExpectations(t)
		})
	}
}

func TestReconcileService_DowngradeFromUnmanagedHigherTier_SkipsHasMember(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID = "proj-unmanaged-down"
		groupBiz  = "biz@example.com"
		userEmail = "user@example.com"
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	// User holds unmanaged Enterprise (rank 12) while config only manages Gemini Business (rank 9).
	entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
	bizPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "biz-pool-1")

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, groupBiz, "").Return([]models.Member{
		{Email: userEmail, Type: models.MemberTypeUser},
	}, "", nil)
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: userEmail, LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: reconcileFixedNow.AddDate(0, 0, -2)},
	}, "", nil)
	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
		{UserEmail: userEmail, SKU: models.SKUGeminiBusiness, Location: models.LocationGlobal, LicenseConfigPath: bizPath, Action: models.LicenseActionGrant},
	}).Return(nil).Once()

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUGeminiBusiness, Location: models.LocationGlobal, Groups: []string{groupBiz}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, 1, resp.LicensesDowngraded)
	idp.AssertNotCalled(t, "HasMember")
	geminiClient.AssertExpectations(t)
}

func TestReconcileService_BatchedMovesAndStrictPhaseOrdering(t *testing.T) {
	// Tests #17 and #18 together:
	// - Multiple downgrades, multiple upgrades, and multiple grants are each batched
	//   into a single BatchUpdateUserLicenses call per target key (not 1-by-1).
	// - Writes execute strictly in order: revokes -> downgrades -> upgrades -> grants.
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID = "proj-order"
		groupEnt  = "ent@example.com"
		groupBiz  = "biz@example.com"
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
	bizPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "biz-pool-1")

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, groupEnt, "").Return([]models.Member{
		{Email: "up-b@example.com", Type: models.MemberTypeUser},
		{Email: "up-a@example.com", Type: models.MemberTypeUser},
		{Email: "new-b@example.com", Type: models.MemberTypeUser},
		{Email: "new-a@example.com", Type: models.MemberTypeUser},
	}, "", nil)
	idp.On("ListMembers", mock.Anything, groupBiz, "").Return([]models.Member{
		{Email: "down-b@example.com", Type: models.MemberTypeUser},
		{Email: "down-a@example.com", Type: models.MemberTypeUser},
	}, "", nil)

	recent := reconcileFixedNow.AddDate(0, 0, -2)
	stale := reconcileFixedNow.AddDate(0, 0, -60)
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: "rev-1@example.com", LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: stale},
		{UserEmail: "down-b@example.com", LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: "down-a@example.com", LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: "up-b@example.com", LicenseConfigPath: bizPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: "up-a@example.com", LicenseConfigPath: bizPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
	}, "", nil)

	idp.On("HasMember", mock.Anything, groupEnt, "down-b@example.com").Return(false, nil).Once()
	idp.On("HasMember", mock.Anything, groupEnt, "down-a@example.com").Return(false, nil).Once()

	var recordedBatches [][]models.LicenseUpdate
	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.Anything).
		Run(func(args mock.Arguments) {
			batch := args.Get(3).([]models.LicenseUpdate)
			cp := make([]models.LicenseUpdate, len(batch))
			copy(cp, batch)
			recordedBatches = append(recordedBatches, cp)
		}).
		Return(nil)

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{groupEnt}},
			{SubscriptionTier: models.SKUGeminiBusiness, Location: models.LocationGlobal, Groups: []string{groupBiz}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, 1, resp.LicensesRevoked)
	assert.Equal(t, 2, resp.LicensesDowngraded)
	assert.Equal(t, 2, resp.LicensesUpgraded)
	assert.Equal(t, 2, resp.LicensesGranted)

	// Expect exactly 4 batched calls in strict phase order: revokes -> downgrades -> upgrades -> grants.
	require.Len(t, recordedBatches, 4)

	// Phase 1: Revoke
	require.Len(t, recordedBatches[0], 1)
	assert.Equal(t, models.LicenseActionRevoke, recordedBatches[0][0].Action)
	assert.Equal(t, "rev-1@example.com", recordedBatches[0][0].UserEmail)

	// Phase 2: Downgrades (batched together, deterministically sorted)
	require.Len(t, recordedBatches[1], 2)
	assert.Equal(t, models.LicenseActionGrant, recordedBatches[1][0].Action)
	assert.Equal(t, bizPath, recordedBatches[1][0].LicenseConfigPath)
	assert.Equal(t, "down-a@example.com", recordedBatches[1][0].UserEmail)
	assert.Equal(t, "down-b@example.com", recordedBatches[1][1].UserEmail)

	// Phase 3: Upgrades (batched together, deterministically sorted)
	require.Len(t, recordedBatches[2], 2)
	assert.Equal(t, entPath, recordedBatches[2][0].LicenseConfigPath)
	assert.Equal(t, "up-a@example.com", recordedBatches[2][0].UserEmail)
	assert.Equal(t, "up-b@example.com", recordedBatches[2][1].UserEmail)

	// Phase 4: New grants (batched together, deterministically sorted)
	require.Len(t, recordedBatches[3], 2)
	assert.Equal(t, entPath, recordedBatches[3][0].LicenseConfigPath)
	assert.Equal(t, "new-a@example.com", recordedBatches[3][0].UserEmail)
	assert.Equal(t, "new-b@example.com", recordedBatches[3][1].UserEmail)
}

func TestReconcileService_DirectLawMode(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID = "proj-direct-law"
		subA      = "sub-a"
		subB      = "sub-b"
		subC      = "sub-c"
		groupA    = "grp-a@example.com"
		groupB    = "grp-b@example.com"
		groupC    = "grp-c@example.com"
	)

	pathA := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, subA)
	pathB := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, subB)
	pathC := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, subC)

	// Direct-law index keys by SubscriptionID (empty SKU on key), with SKU populated on entry.
	idx := models.LicenseConfigIndex{
		{SubscriptionID: subA, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
			{Path: pathA, SKU: models.SKUEnterprise, AllocatedCount: 100},
		},
		{SubscriptionID: subB, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
			{Path: pathB, SKU: models.SKUEnterprise, AllocatedCount: 100},
		},
		{SubscriptionID: subC, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
			{Path: pathC, SKU: models.SKUGeminiBusiness, AllocatedCount: 100},
		},
	}

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, true).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)

	// Config order: subA (idx 0, Enterprise), subB (idx 1, Enterprise), subC (idx 2, GeminiBusiness).
	// In direct-law mode, LAST listed entry wins even though GeminiBusiness has lower SKU precedence than Enterprise.
	idp.On("ListMembers", mock.Anything, groupA, "").Return([]models.Member{
		{Email: "stay-a@example.com", Type: models.MemberTypeUser},
		{Email: "up-a-to-b@example.com", Type: models.MemberTypeUser},
		{Email: "down-c-to-b@example.com", Type: models.MemberTypeUser}, // cached only in A, but HasMember finds B
		{Email: "win-last@example.com", Type: models.MemberTypeUser},
	}, "", nil)
	idp.On("ListMembers", mock.Anything, groupB, "").Return([]models.Member{
		{Email: "up-a-to-b@example.com", Type: models.MemberTypeUser},
	}, "", nil)
	idp.On("ListMembers", mock.Anything, groupC, "").Return([]models.Member{
		{Email: "win-last@example.com", Type: models.MemberTypeUser},
	}, "", nil)

	recent := reconcileFixedNow.AddDate(0, 0, -1)
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: "stay-a@example.com", LicenseConfigPath: pathA, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: "up-a-to-b@example.com", LicenseConfigPath: pathA, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: "down-c-to-b@example.com", LicenseConfigPath: pathC, State: models.LicenseStateAssigned, LastLoginTime: recent},
	}, "", nil)

	// Downgrade confirmation for down-c-to-b (held idx 2, cached target idx 0):
	// checks reverse config order: idx 2 (groupC -> false), then idx 1 (groupB -> true) -> retargets to subB!
	idp.On("HasMember", mock.Anything, groupC, "down-c-to-b@example.com").Return(false, nil).Once()
	idp.On("HasMember", mock.Anything, groupB, "down-c-to-b@example.com").Return(true, nil).Once()

	var batches [][]models.LicenseUpdate
	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.Anything).
		Run(func(args mock.Arguments) {
			b := args.Get(3).([]models.LicenseUpdate)
			cp := make([]models.LicenseUpdate, len(b))
			copy(cp, b)
			batches = append(batches, cp)
		}).Return(nil)

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, SubscriptionID: reconcileStrPtr(subA), Location: models.LocationGlobal, Groups: []string{groupA}},
			{SubscriptionTier: models.SKUEnterprise, SubscriptionID: reconcileStrPtr(subB), Location: models.LocationGlobal, Groups: []string{groupB}},
			{SubscriptionTier: models.SKUGeminiBusiness, SubscriptionID: reconcileStrPtr(subC), Location: models.LocationGlobal, Groups: []string{groupC}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{DirectLaw: reconcileBoolPtr(true)})

	require.NoError(t, err)
	assert.True(t, resp.DirectLaw)
	assert.Equal(t, 1, resp.LicensesUnchanged)
	assert.Equal(t, 1, resp.LicensesDowngraded)
	assert.Equal(t, 1, resp.LicensesUpgraded)
	assert.Equal(t, 1, resp.LicensesGranted)

	// Phase order: downgrade (down-c-to-b -> subB) -> upgrade (up-a-to-b -> subB) -> grant (win-last -> subC).
	require.Len(t, batches, 3)
	assert.Equal(t, "down-c-to-b@example.com", batches[0][0].UserEmail)
	assert.Equal(t, pathB, batches[0][0].LicenseConfigPath)
	assert.Equal(t, "up-a-to-b@example.com", batches[1][0].UserEmail)
	assert.Equal(t, pathB, batches[1][0].LicenseConfigPath)
	assert.Equal(t, "win-last@example.com", batches[2][0].UserEmail)
	assert.Equal(t, pathC, batches[2][0].LicenseConfigPath)
	idp.AssertExpectations(t)
}

func TestReconcileService_ChunkingOverMaxBatchSize_HomogeneousCalls(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID   = "proj-chunking"
		group       = "large@example.com"
		revokeCount = 125
		grantCount  = 130
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)

	members := make([]models.Member, grantCount)
	for i := range members {
		members[i] = models.Member{Email: fmt.Sprintf("new-%03d@example.com", i), Type: models.MemberTypeUser}
	}
	idp.On("ListMembers", mock.Anything, group, "").Return(members, "", nil)

	stale := reconcileFixedNow.AddDate(0, 0, -45)
	licenses := make([]models.UserLicense, revokeCount)
	for i := range licenses {
		licenses[i] = models.UserLicense{
			UserEmail:         fmt.Sprintf("stale-%03d@example.com", i),
			LicenseConfigPath: entPath,
			State:             models.LicenseStateAssigned,
			LastLoginTime:     stale,
		}
	}
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return(licenses, "", nil)

	var revokeSizes, grantSizes []int
	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.Anything).
		Run(func(args mock.Arguments) {
			batch := args.Get(3).([]models.LicenseUpdate)
			require.LessOrEqual(t, len(batch), models.MaxBatchSize)
			require.NotEmpty(t, batch)
			action := batch[0].Action
			for _, u := range batch {
				assert.Equal(t, action, u.Action, "grants and revokes must never share a batch call")
			}
			if action == models.LicenseActionRevoke {
				revokeSizes = append(revokeSizes, len(batch))
			} else {
				grantSizes = append(grantSizes, len(batch))
			}
		}).Return(nil)

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, revokeCount, resp.LicensesRevoked)
	assert.Equal(t, grantCount, resp.LicensesGranted)
	assert.Equal(t, []int{100, 25}, revokeSizes)
	assert.Equal(t, []int{100, 30}, grantSizes)
}

func TestReconcileService_ExhaustionAndMultiPoolSpill(t *testing.T) {
	t.Run("new grant spills across pools and soft-fails remainder", func(t *testing.T) {
		ctx := context.Background()
		idp := new(MockIdpClient)
		geminiClient := new(MockGeminiClient)
		rm := new(MockResourceManagerClient)

		const (
			projectID = "proj-spill-grant"
			group     = "ent@example.com"
		)

		pool1 := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
		pool2 := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-2")
		idx := models.LicenseConfigIndex{
			{SKU: models.SKUEnterprise, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
				{Path: pool1, SKU: models.SKUEnterprise, AllocatedCount: 1},
				{Path: pool2, SKU: models.SKUEnterprise, AllocatedCount: 1},
			},
		}

		geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
		rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
		idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{
			{Email: "u1@example.com", Type: models.MemberTypeUser},
			{Email: "u2@example.com", Type: models.MemberTypeUser},
			{Email: "u3@example.com", Type: models.MemberTypeUser},
		}, "", nil)
		geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{}, "", nil)

		// Pool 1 batch of 3 fails exhausted -> usage stats -> 1-by-1: u1 succeeds, u2 hits hard limit.
		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.MatchedBy(func(u []models.LicenseUpdate) bool {
			return len(u) == 3 && u[0].LicenseConfigPath == pool1
		})).Return(models.ErrLicensesExhausted).Once()
		geminiClient.On("FetchLicenseUsageStats", mock.Anything, reconcileTestProjectNumber, models.LocationGlobal).
			Return(map[string]int64{pool1: 0, pool2: 0}, nil).Times(2)
		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
			{UserEmail: "u1@example.com", SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: pool1, Action: models.LicenseActionGrant},
		}).Return(nil).Once()
		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
			{UserEmail: "u2@example.com", SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: pool1, Action: models.LicenseActionGrant},
		}).Return(models.ErrLicensesExhausted).Once()

		// Pool 2 receives remainder [u2, u3] -> batch fails exhausted -> usage stats -> 1-by-1: u2 succeeds, u3 soft-fails.
		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.MatchedBy(func(u []models.LicenseUpdate) bool {
			return len(u) == 2 && u[0].LicenseConfigPath == pool2 && u[0].UserEmail == "u2@example.com" && u[1].UserEmail == "u3@example.com"
		})).Return(models.ErrLicensesExhausted).Once()
		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
			{UserEmail: "u2@example.com", SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: pool2, Action: models.LicenseActionGrant},
		}).Return(nil).Once()
		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
			{UserEmail: "u3@example.com", SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: pool2, Action: models.LicenseActionGrant},
		}).Return(models.ErrLicensesExhausted).Once()

		cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
			projectID: {
				{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
			},
		})

		svc := reconcileNewTestService(idp, geminiClient, rm)
		resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

		require.NoError(t, err)
		assert.Equal(t, 2, resp.LicensesGranted)
		assert.Equal(t, 1, resp.LicensesSoftFailed)
		geminiClient.AssertExpectations(t)
	})

	t.Run("upgrade into full pool spills and soft-fails without revoking old seat", func(t *testing.T) {
		ctx := context.Background()
		idp := new(MockIdpClient)
		geminiClient := new(MockGeminiClient)
		rm := new(MockResourceManagerClient)

		const (
			projectID = "proj-spill-upgrade"
			groupEnt  = "ent@example.com"
		)

		pool1 := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
		pool2 := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-2")
		bizPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "biz-pool-1")
		idx := models.LicenseConfigIndex{
			{SKU: models.SKUEnterprise, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
				{Path: pool1, SKU: models.SKUEnterprise, AllocatedCount: 1},
				{Path: pool2, SKU: models.SKUEnterprise, AllocatedCount: 1},
			},
			{SKU: models.SKUGeminiBusiness, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
				{Path: bizPath, SKU: models.SKUGeminiBusiness, AllocatedCount: 10},
			},
		}

		geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
		rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
		idp.On("ListMembers", mock.Anything, groupEnt, "").Return([]models.Member{
			{Email: "u1@example.com", Type: models.MemberTypeUser},
			{Email: "u2@example.com", Type: models.MemberTypeUser},
		}, "", nil)

		recent := reconcileFixedNow.AddDate(0, 0, -1)
		geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
			{UserEmail: "u1@example.com", LicenseConfigPath: bizPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
			{UserEmail: "u2@example.com", LicenseConfigPath: bizPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		}, "", nil)

		// Pool 1 exhausted on batch and 1-by-1 -> spills both to pool 2 -> pool 2 seats u1 and soft-fails u2.
		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.MatchedBy(func(u []models.LicenseUpdate) bool {
			return len(u) == 2 && u[0].LicenseConfigPath == pool1
		})).Return(models.ErrLicensesExhausted).Once()
		geminiClient.On("FetchLicenseUsageStats", mock.Anything, reconcileTestProjectNumber, models.LocationGlobal).
			Return(map[string]int64{pool1: 1, pool2: 0}, nil).Times(2)
		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
			{UserEmail: "u1@example.com", SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: pool1, Action: models.LicenseActionGrant},
		}).Return(models.ErrLicensesExhausted).Once()

		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.MatchedBy(func(u []models.LicenseUpdate) bool {
			return len(u) == 2 && u[0].LicenseConfigPath == pool2
		})).Return(models.ErrLicensesExhausted).Once()
		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
			{UserEmail: "u1@example.com", SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: pool2, Action: models.LicenseActionGrant},
		}).Return(nil).Once()
		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
			{UserEmail: "u2@example.com", SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: pool2, Action: models.LicenseActionGrant},
		}).Return(models.ErrLicensesExhausted).Once()

		cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
			projectID: {
				{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{groupEnt}},
			},
		})

		svc := reconcileNewTestService(idp, geminiClient, rm)
		resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

		require.NoError(t, err)
		assert.Equal(t, 1, resp.LicensesUpgraded)
		assert.Equal(t, 1, resp.LicensesSoftFailed)
		assert.Equal(t, 0, resp.LicensesRevoked, "soft-failed upgrade must never revoke user's existing seat")
		geminiClient.AssertExpectations(t)
	})
}

func TestReconcileService_DeterministicUpdateOrderAcrossRuns(t *testing.T) {
	ctx := context.Background()
	const (
		projectID = "proj-deterministic"
		group     = "grp@example.com"
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
		},
	})

	runOnce := func() []string {
		idp := new(MockIdpClient)
		geminiClient := new(MockGeminiClient)
		rm := new(MockResourceManagerClient)

		geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
		rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
		idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{
			{Email: "zoe@example.com", Type: models.MemberTypeUser},
			{Email: "Alice@example.com", Type: models.MemberTypeUser},
			{Email: "mike@example.com", Type: models.MemberTypeUser},
			{Email: "bob@example.com", Type: models.MemberTypeUser},
		}, "", nil)
		geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{}, "", nil)

		var order []string
		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.Anything).
			Run(func(args mock.Arguments) {
				for _, u := range args.Get(3).([]models.LicenseUpdate) {
					order = append(order, u.UserEmail)
				}
			}).Return(nil)

		svc := reconcileNewTestService(idp, geminiClient, rm)
		_, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})
		require.NoError(t, err)
		return order
	}

	want := []string{"Alice@example.com", "bob@example.com", "mike@example.com", "zoe@example.com"}
	for i := 0; i < 5; i++ {
		assert.Equal(t, want, runOnce())
	}
}

// --- 23: Locations ---

func TestReconcileService_MultiLocation_IndependentEntitlements(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID    = "proj-multiloc"
		groupGlobal  = "global-ent@example.com"
		groupUS      = "us-ent@example.com"
		bothLocsUser = "both@example.com"
		usOnlyOnGlob = "us-only@example.com"
	)

	globPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-global")
	usPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationUS, "ent-us")
	idx := models.LicenseConfigIndex{
		{SKU: models.SKUEnterprise, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
			{Path: globPath, SKU: models.SKUEnterprise, AllocatedCount: 100},
		},
		{SKU: models.SKUEnterprise, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationUS}: {
			{Path: usPath, SKU: models.SKUEnterprise, AllocatedCount: 100},
		},
	}

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, groupGlobal, "").Return([]models.Member{
		{Email: bothLocsUser, Type: models.MemberTypeUser},
	}, "", nil)
	idp.On("ListMembers", mock.Anything, groupUS, "").Return([]models.Member{
		{Email: bothLocsUser, Type: models.MemberTypeUser},
		{Email: usOnlyOnGlob, Type: models.MemberTypeUser},
	}, "", nil)

	// In global: usOnlyOnGlob holds a managed global license, but is ONLY in groupUS (not groupGlobal).
	recent := reconcileFixedNow.AddDate(0, 0, -1)
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: usOnlyOnGlob, LicenseConfigPath: globPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
	}, "", nil)
	// Row 5 in global checks ONLY groupGlobal (never groupUS).
	idp.On("HasMember", mock.Anything, groupGlobal, usOnlyOnGlob).Return(false, nil).Once()

	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationUS, "").Return([]models.UserLicense{}, "", nil)

	// Global revokes usOnlyOnGlob, then grants bothLocsUser.
	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
		{UserEmail: usOnlyOnGlob, LicenseConfigPath: globPath, Action: models.LicenseActionRevoke},
	}).Return(nil).Once()
	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
		{UserEmail: bothLocsUser, SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: globPath, Action: models.LicenseActionGrant},
	}).Return(nil).Once()

	// US grants both bothLocsUser and usOnlyOnGlob.
	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationUS, []models.LicenseUpdate{
		{UserEmail: bothLocsUser, SKU: models.SKUEnterprise, Location: models.LocationUS, LicenseConfigPath: usPath, Action: models.LicenseActionGrant},
		{UserEmail: usOnlyOnGlob, SKU: models.SKUEnterprise, Location: models.LocationUS, LicenseConfigPath: usPath, Action: models.LicenseActionGrant},
	}).Return(nil).Once()

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{groupGlobal}},
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationUS, Groups: []string{groupUS}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, 1, resp.LicensesRevokedUnentitled)
	assert.Equal(t, 3, resp.LicensesGranted)
	idp.AssertNotCalled(t, "HasMember", mock.Anything, groupUS, mock.Anything)
	idp.AssertExpectations(t)
	geminiClient.AssertExpectations(t)
}

// --- 24-27: Errors and limits ---

func TestReconcileService_PageLimits(t *testing.T) {
	t.Run("license listing hitting MaxPagesPerGroup warns, keeps revokes, skips new grants", func(t *testing.T) {
		logBuf := reconcileCaptureLogs(t, slog.LevelWarn)

		ctx := context.Background()
		idp := new(MockIdpClient)
		geminiClient := new(MockGeminiClient)
		rm := new(MockResourceManagerClient)

		const (
			projectID = "proj-lic-limit"
			group     = "ent@example.com"
		)

		idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
		entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")

		geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
		rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
		idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{
			{Email: "would-be-granted@example.com", Type: models.MemberTypeUser},
		}, "", nil)

		// Endless license pagination: return one stale user on page 1, empty pages thereafter with non-empty token.
		stale := reconcileFixedNow.AddDate(0, 0, -60)
		geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
			{UserEmail: "stale@example.com", LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: stale},
		}, "next", nil).Once()
		geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "next").
			Return([]models.UserLicense{}, "next", nil)

		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
			{UserEmail: "stale@example.com", LicenseConfigPath: entPath, Action: models.LicenseActionRevoke},
		}).Return(nil).Once()

		cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
			projectID: {
				{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
			},
		})

		svc := reconcileNewTestService(idp, geminiClient, rm)
		resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

		require.NoError(t, err)
		assert.Equal(t, 1, resp.LicensesRevokedStale)
		assert.Equal(t, 0, resp.LicensesGranted, "new grants must be skipped when license listing hits MaxPagesPerGroup")
		geminiClient.AssertNumberOfCalls(t, "ListUserLicenses", models.MaxPagesPerGroup)
		geminiClient.AssertNumberOfCalls(t, "BatchUpdateUserLicenses", 1)
		assert.Contains(t, logBuf.String(), "license listing exceeded page limit, truncating")
	})

	t.Run("group listing hitting MaxPagesPerGroup warns and continues with HasMember protection", func(t *testing.T) {
		logBuf := reconcileCaptureLogs(t, slog.LevelWarn)

		ctx := context.Background()
		idp := new(MockIdpClient)
		geminiClient := new(MockGeminiClient)
		rm := new(MockResourceManagerClient)

		const (
			projectID     = "proj-grp-limit"
			group         = "huge@example.com"
			truncatedUser = "beyond-limit@example.com"
		)

		idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
		entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")

		geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
		rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)

		idp.On("ListMembers", mock.Anything, group, mock.Anything).Return([]models.Member{}, "next", nil)
		geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
			{UserEmail: truncatedUser, LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: reconcileFixedNow.AddDate(0, 0, -1)},
		}, "", nil)
		// HasMember protects truncatedUser from being revoked despite missing from truncated cache.
		idp.On("HasMember", mock.Anything, group, truncatedUser).Return(true, nil).Once()

		cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
			projectID: {
				{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
			},
		})

		svc := reconcileNewTestService(idp, geminiClient, rm)
		resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

		require.NoError(t, err)
		assert.Equal(t, 1, resp.LicensesUnchanged)
		assert.Equal(t, 0, resp.LicensesRevoked)
		idp.AssertNumberOfCalls(t, "ListMembers", models.MaxPagesPerGroup)
		geminiClient.AssertNotCalled(t, "BatchUpdateUserLicenses")
		assert.Contains(t, logBuf.String(), "group member enumeration exceeded page limit, truncating")
	})
}

func TestReconcileService_MissingPoolInIndex_FailsBeforeAnyWrite(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID = "proj-missing-pool"
		group     = "ent@example.com"
	)

	// Empty index: target key has no pool.
	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).
		Return(models.LicenseConfigIndex{}, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{
		{Email: "alice@example.com", Type: models.MemberTypeUser},
	}, "", nil)

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	_, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "no licenseConfig found")
	geminiClient.AssertNotCalled(t, "ListUserLicenses")
	geminiClient.AssertNotCalled(t, "BatchUpdateUserLicenses")
}

func TestReconcileService_PortErrors_PropagateAndHalt(t *testing.T) {
	const (
		projectID = "proj-port-err"
		group     = "ent@example.com"
	)

	entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
		},
	})

	tests := []struct {
		name      string
		setup     func(idp *MockIdpClient, geminiClient *MockGeminiClient, rm *MockResourceManagerClient)
		wantErrIs error
	}{
		{
			name: "FetchLicenseConfigIndex error",
			setup: func(_ *MockIdpClient, geminiClient *MockGeminiClient, _ *MockResourceManagerClient) {
				geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).
					Return(models.LicenseConfigIndex(nil), models.ErrAPIUnavailable)
			},
			wantErrIs: models.ErrAPIUnavailable,
		},
		{
			name: "ResolveProjectNumber error",
			setup: func(_ *MockIdpClient, geminiClient *MockGeminiClient, rm *MockResourceManagerClient) {
				geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
				rm.On("ResolveProjectNumber", mock.Anything, projectID).Return("", models.ErrAPIUnauthorized)
			},
			wantErrIs: models.ErrAPIUnauthorized,
		},
		{
			name: "ListMembers error",
			setup: func(idp *MockIdpClient, geminiClient *MockGeminiClient, rm *MockResourceManagerClient) {
				geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
				rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
				idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member(nil), "", models.ErrMemberListFailed)
			},
			wantErrIs: models.ErrMemberListFailed,
		},
		{
			name: "ListUserLicenses error",
			setup: func(idp *MockIdpClient, geminiClient *MockGeminiClient, rm *MockResourceManagerClient) {
				geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
				rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
				idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{}, "", nil)
				geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").
					Return([]models.UserLicense(nil), "", models.ErrLicenseListFailed)
			},
			wantErrIs: models.ErrLicenseListFailed,
		},
		{
			name: "HasMember error",
			setup: func(idp *MockIdpClient, geminiClient *MockGeminiClient, rm *MockResourceManagerClient) {
				geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
				rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
				idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{}, "", nil)
				geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
					{UserEmail: "u@example.com", LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: reconcileFixedNow.AddDate(0, 0, -1)},
				}, "", nil)
				idp.On("HasMember", mock.Anything, group, "u@example.com").Return(false, models.ErrMembershipCheckFailed)
			},
			wantErrIs: models.ErrMembershipCheckFailed,
		},
		{
			name: "BatchUpdateUserLicenses error",
			setup: func(idp *MockIdpClient, geminiClient *MockGeminiClient, rm *MockResourceManagerClient) {
				geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
				rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
				idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{
					{Email: "u@example.com", Type: models.MemberTypeUser},
				}, "", nil)
				geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{}, "", nil)
				geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.Anything).
					Return(models.ErrBatchUpdateFailed)
			},
			wantErrIs: models.ErrBatchUpdateFailed,
		},
		{
			name: "FetchLicenseUsageStats error after exhaustion",
			setup: func(idp *MockIdpClient, geminiClient *MockGeminiClient, rm *MockResourceManagerClient) {
				geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
				rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
				idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{
					{Email: "u@example.com", Type: models.MemberTypeUser},
				}, "", nil)
				geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{}, "", nil)
				geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.Anything).
					Return(models.ErrLicensesExhausted)
				geminiClient.On("FetchLicenseUsageStats", mock.Anything, reconcileTestProjectNumber, models.LocationGlobal).
					Return(map[string]int64(nil), models.ErrAPIRateLimited)
			},
			wantErrIs: models.ErrAPIRateLimited,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			idp := new(MockIdpClient)
			geminiClient := new(MockGeminiClient)
			rm := new(MockResourceManagerClient)
			tc.setup(idp, geminiClient, rm)

			svc := reconcileNewTestService(idp, geminiClient, rm)
			_, err := svc.Run(context.Background(), cfg, dto.SyncReconcileRequest{})

			require.Error(t, err)
			assert.ErrorIs(t, err, tc.wantErrIs)
		})
	}
}

func TestReconcileService_CancelledContext_ReturnsBeforeAnyPortCall(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		"proj-cancel": {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{"grp@example.com"}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	_, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)
	geminiClient.AssertNotCalled(t, "FetchLicenseConfigIndex")
	rm.AssertNotCalled(t, "ResolveProjectNumber")
	idp.AssertNotCalled(t, "ListMembers")
	geminiClient.AssertNotCalled(t, "ListUserLicenses")
	geminiClient.AssertNotCalled(t, "BatchUpdateUserLicenses")
}

// --- 28-31: Dry run, reporting, PII, and external modification warning ---

func TestReconcileService_DryRun_NoWritesAndAccurateCounts(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID = "proj-dryrun"
		groupEnt  = "ent@example.com"
		groupBiz  = "biz@example.com"
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
	bizPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "biz-pool-1")

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, groupEnt, "").Return([]models.Member{
		{Email: "stay@example.com", Type: models.MemberTypeUser},
		{Email: "upgrade@example.com", Type: models.MemberTypeUser},
		{Email: "new-grant@example.com", Type: models.MemberTypeUser},
		{Email: "held-back@example.com", Type: models.MemberTypeUser},
	}, "", nil)
	idp.On("ListMembers", mock.Anything, groupBiz, "").Return([]models.Member{
		{Email: "downgrade@example.com", Type: models.MemberTypeUser},
	}, "", nil)

	recent := reconcileFixedNow.AddDate(0, 0, -2)
	stale := reconcileFixedNow.AddDate(0, 0, -50)
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: "stay@example.com", LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: "upgrade@example.com", LicenseConfigPath: bizPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: "downgrade@example.com", LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: "stale@example.com", LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: stale},
		{UserEmail: "unentitled@example.com", LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: "held-back@example.com", State: models.LicenseStateRevoked, LastLoginTime: stale},
	}, "", nil)

	// Read-only HasMember confirmations still execute in dry run.
	idp.On("HasMember", mock.Anything, groupEnt, "unentitled@example.com").Return(false, nil).Once()
	idp.On("HasMember", mock.Anything, groupBiz, "unentitled@example.com").Return(false, nil).Once()
	idp.On("HasMember", mock.Anything, groupEnt, "downgrade@example.com").Return(false, nil).Once()

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{groupEnt}},
			{SubscriptionTier: models.SKUGeminiBusiness, Location: models.LocationGlobal, Groups: []string{groupBiz}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{DryRun: reconcileBoolPtr(true)})

	require.NoError(t, err)
	assert.True(t, resp.DryRun)
	assert.Equal(t, 5, resp.UsersEvaluated)
	assert.Equal(t, 2, resp.LicensesRevoked)
	assert.Equal(t, 1, resp.LicensesRevokedStale)
	assert.Equal(t, 1, resp.LicensesRevokedUnentitled)
	assert.Equal(t, 1, resp.LicensesDowngraded)
	assert.Equal(t, 1, resp.LicensesUpgraded)
	assert.Equal(t, 1, resp.LicensesGranted)
	assert.Equal(t, 1, resp.LicensesHeldBackStale)
	assert.Equal(t, 1, resp.LicensesUnchanged)
	assert.Equal(t, 0, resp.LicensesSoftFailed)

	geminiClient.AssertNotCalled(t, "BatchUpdateUserLicenses")
	geminiClient.AssertNotCalled(t, "FetchLicenseUsageStats")
	idp.AssertExpectations(t)
}

func TestReconcileService_ReportingLogsAndPIIPolicy(t *testing.T) {
	// Tests #29 and #30 together:
	// - Exercises every action and verifies response + structured log fields
	//   ("project processed" with licenses_granted_<tier>, "reconcile workflow complete").
	// - Verifies INFO and WARN logs contain zero user email addresses except
	//   problematic_username on ErrInvalidMemberKey.
	logBuf := reconcileCaptureLogs(t, slog.LevelInfo)

	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID       = "proj-report"
		groupEnt        = "ent@example.com"
		groupFL         = "fl@example.com"
		stayEmail       = "pii-stay@example.com"
		upgradeEmail    = "pii-upgrade@example.com"
		downgradeEmail  = "pii-downgrade@example.com"
		newGrantEmail   = "pii-newgrant@example.com"
		heldBackEmail   = "pii-heldback@example.com"
		staleEmail      = "pii-stale@example.com"
		unentitledEmail = "pii-unentitled@example.com"
		badKeyEmail     = "pii-badkey@@example.com"
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
	flPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "fl-pool-1")

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, groupEnt, "").Return([]models.Member{
		{Email: stayEmail, Type: models.MemberTypeUser},
		{Email: upgradeEmail, Type: models.MemberTypeUser},
		{Email: newGrantEmail, Type: models.MemberTypeUser},
		{Email: heldBackEmail, Type: models.MemberTypeUser},
	}, "", nil)
	idp.On("ListMembers", mock.Anything, groupFL, "").Return([]models.Member{
		{Email: downgradeEmail, Type: models.MemberTypeUser},
	}, "", nil)

	recent := reconcileFixedNow.AddDate(0, 0, -2)
	stale := reconcileFixedNow.AddDate(0, 0, -50)
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: stayEmail, LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: upgradeEmail, LicenseConfigPath: flPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: downgradeEmail, LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: staleEmail, LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: stale},
		{UserEmail: unentitledEmail, LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: badKeyEmail, LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: heldBackEmail, State: models.LicenseStateRevoked, LastLoginTime: stale},
	}, "", nil)

	idp.On("HasMember", mock.Anything, groupEnt, unentitledEmail).Return(false, nil).Once()
	idp.On("HasMember", mock.Anything, groupFL, unentitledEmail).Return(false, nil).Once()
	idp.On("HasMember", mock.Anything, groupEnt, badKeyEmail).
		Return(false, fmt.Errorf("%w: %w", models.ErrMembershipCheckFailed, models.ErrInvalidMemberKey)).Once()
	idp.On("HasMember", mock.Anything, groupEnt, downgradeEmail).Return(false, nil).Once()

	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.Anything).Return(nil)

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{groupEnt}},
			{SubscriptionTier: models.SKUFrontlineWorker, Location: models.LocationGlobal, Groups: []string{groupFL}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, 6, resp.UsersEvaluated)
	assert.Equal(t, resp.LicensesRevokedStale+resp.LicensesRevokedUnentitled, resp.LicensesRevoked)
	assert.Equal(t, 2, resp.LicensesRevoked)
	assert.Equal(t, 1, resp.LicensesRevokedStale)
	assert.Equal(t, 1, resp.LicensesRevokedUnentitled)
	assert.Equal(t, 1, resp.LicensesDowngraded)
	assert.Equal(t, 1, resp.LicensesUpgraded)
	assert.Equal(t, 1, resp.LicensesGranted)
	assert.Equal(t, 1, resp.LicensesHeldBackStale)
	assert.Equal(t, 1, resp.LicensesUnchanged)
	assert.Equal(t, 2, resp.GroupsProcessed)

	// Verify log lines and Joiner-compatible per-tier counts.
	records := reconcileParseLogLines(t, logBuf)
	var projRec, completeRec map[string]any
	for _, r := range records {
		switch r["msg"] {
		case "project processed":
			projRec = r
		case "reconcile workflow complete":
			completeRec = r
		}
	}

	require.NotNil(t, projRec, "missing 'project processed' log")
	// Enterprise received 1 upgrade + 1 new grant = 2; Frontline Worker received 1 downgrade = 1.
	assert.Equal(t, float64(2), projRec["licenses_granted_enterprise"])
	assert.Equal(t, float64(1), projRec["licenses_granted_frontline_worker"])
	assert.Equal(t, float64(2), projRec["licenses_revoked"])
	assert.Equal(t, float64(1), projRec["licenses_revoked_stale"])
	assert.Equal(t, float64(1), projRec["licenses_revoked_unentitled"])
	assert.Equal(t, float64(1), projRec["licenses_downgraded"])
	assert.Equal(t, float64(1), projRec["licenses_upgraded"])
	assert.Equal(t, float64(1), projRec["licenses_granted"])
	assert.Equal(t, float64(1), projRec["licenses_held_back_stale"])
	assert.Equal(t, float64(1), projRec["licenses_unchanged"])

	require.NotNil(t, completeRec, "missing 'reconcile workflow complete' log")
	assert.Equal(t, float64(2), completeRec["licenses_revoked"])
	assert.Equal(t, float64(1), completeRec["licenses_granted"])

	// PII check: no user email address at INFO or above except badKeyEmail in problematic_username.
	rawLogs := logBuf.String()
	for _, forbidden := range []string{stayEmail, upgradeEmail, downgradeEmail, newGrantEmail, heldBackEmail, staleEmail, unentitledEmail} {
		assert.NotContains(t, rawLogs, forbidden, "PII leaked in INFO+ logs: %s", forbidden)
	}
	assert.Contains(t, rawLogs, badKeyEmail, "expected problematic_username in ErrInvalidMemberKey WARN")
}

func TestReconcileService_ExternalModificationWarning(t *testing.T) {
	staleLogin := reconcileFixedNow.AddDate(0, 0, -45) // became stale at -15 days (threshold 30)
	thresholdBoundary := staleLogin.AddDate(0, 0, 30)

	tests := []struct {
		name              string
		licenses          []models.UserLicense
		wantCount         int
		wantWarnLineCount int
	}{
		{
			name: "UpdateTime after lastSeen + threshold emits WARN once per project even with multiple stale regrants",
			licenses: []models.UserLicense{
				{
					UserEmail:     "u1@example.com",
					State:         models.LicenseStateAssigned,
					LastLoginTime: staleLogin,
					UpdateTime:    thresholdBoundary.Add(time.Hour),
				},
				{
					UserEmail:     "u2@example.com",
					State:         models.LicenseStateAssigned,
					LastLoginTime: staleLogin,
					UpdateTime:    thresholdBoundary.Add(24 * time.Hour),
				},
			},
			wantCount:         2,
			wantWarnLineCount: 1,
		},
		{
			name: "zero UpdateTime does not increment or warn",
			licenses: []models.UserLicense{
				{
					UserEmail:     "u1@example.com",
					State:         models.LicenseStateAssigned,
					LastLoginTime: staleLogin,
					UpdateTime:    time.Time{},
				},
			},
			wantCount:         0,
			wantWarnLineCount: 0,
		},
		{
			name: "zero lastSeen does not increment or warn",
			licenses: []models.UserLicense{
				{
					UserEmail:  "u1@example.com",
					State:      models.LicenseStateAssigned,
					UpdateTime: reconcileFixedNow.Add(-time.Hour),
				},
			},
			wantCount:         0,
			wantWarnLineCount: 0,
		},
		{
			name: "UpdateTime equal to lastSeen + threshold does not increment or warn",
			licenses: []models.UserLicense{
				{
					UserEmail:     "u1@example.com",
					State:         models.LicenseStateAssigned,
					LastLoginTime: staleLogin,
					UpdateTime:    thresholdBoundary,
				},
			},
			wantCount:         0,
			wantWarnLineCount: 0,
		},
		{
			name: "UpdateTime before lastSeen + threshold does not increment or warn",
			licenses: []models.UserLicense{
				{
					UserEmail:     "u1@example.com",
					State:         models.LicenseStateAssigned,
					LastLoginTime: staleLogin,
					UpdateTime:    thresholdBoundary.Add(-time.Hour),
				},
			},
			wantCount:         0,
			wantWarnLineCount: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logBuf := reconcileCaptureLogs(t, slog.LevelWarn)

			ctx := context.Background()
			idp := new(MockIdpClient)
			geminiClient := new(MockGeminiClient)
			rm := new(MockResourceManagerClient)

			const (
				projectID = "proj-ext-mod"
				group     = "ent@example.com"
			)

			idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
			entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
			for i := range tc.licenses {
				tc.licenses[i].LicenseConfigPath = entPath
			}

			geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
			rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
			idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{}, "", nil)
			geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return(tc.licenses, "", nil)
			geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.Anything).Return(nil)

			cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
				projectID: {
					{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
				},
			})

			svc := reconcileNewTestService(idp, geminiClient, rm)
			resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

			require.NoError(t, err)
			assert.Equal(t, tc.wantCount, resp.LicensesRegrantedWhileStale)

			records := reconcileParseLogLines(t, logBuf)
			warnCount := 0
			for _, r := range records {
				if r["msg"] == externalModificationWarnMsg {
					warnCount++
					assert.Equal(t, projectID, r["project_id"])
					assert.Equal(t, float64(tc.wantCount), r["licenses_regranted_while_stale"])
				}
			}
			assert.Equal(t, tc.wantWarnLineCount, warnCount)
		})
	}
}

// --- Rev 4 review fix tests ---

func TestReconcileService_MissingPoolInLaterLocation_FailsBeforeAnyWrite(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID   = "proj-later-loc-missing"
		groupGlobal = "ent-global@example.com"
		groupUS     = "ent-us@example.com"
	)

	// Index has a global Enterprise pool, but no US Enterprise pool.
	idx := models.LicenseConfigIndex{
		{SKU: models.SKUEnterprise, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
			{Path: reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-global-1"), SKU: models.SKUEnterprise, AllocatedCount: 100},
		},
	}

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, groupGlobal, "").Return([]models.Member{
		{Email: "u-global@example.com", Type: models.MemberTypeUser},
	}, "", nil)
	idp.On("ListMembers", mock.Anything, groupUS, "").Return([]models.Member{
		{Email: "u-us@example.com", Type: models.MemberTypeUser},
	}, "", nil)

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{groupGlobal}},
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationUS, Groups: []string{groupUS}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	_, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "no licenseConfig found")
	geminiClient.AssertNotCalled(t, "ListUserLicenses")
	geminiClient.AssertNotCalled(t, "BatchUpdateUserLicenses")
}

func TestReconcileService_HasMemberTierWithoutPool_LeftUnchanged(t *testing.T) {
	t.Run("Row 5", func(t *testing.T) {
		logBuf := reconcileCaptureLogs(t, slog.LevelWarn)

		ctx := context.Background()
		idp := new(MockIdpClient)
		geminiClient := new(MockGeminiClient)
		rm := new(MockResourceManagerClient)

		const (
			projectID = "proj-row5-nopool"
			groupEnt  = "ent@example.com"
			groupFL   = "fl@example.com"
			userEmail = "alice@example.com"
		)

		entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
		// Index has Enterprise only; Frontline Worker has no pool.
		idx := models.LicenseConfigIndex{
			{SKU: models.SKUEnterprise, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
				{Path: entPath, SKU: models.SKUEnterprise, AllocatedCount: 100},
			},
		}

		geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
		rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
		idp.On("ListMembers", mock.Anything, groupEnt, "").Return([]models.Member{}, "", nil)
		idp.On("ListMembers", mock.Anything, groupFL, "").Return([]models.Member{}, "", nil)
		geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
			{UserEmail: userEmail, LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: reconcileFixedNow.AddDate(0, 0, -2)},
		}, "", nil)
		idp.On("HasMember", mock.Anything, groupEnt, userEmail).Return(false, nil).Once()
		idp.On("HasMember", mock.Anything, groupFL, userEmail).Return(true, nil).Once()

		cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
			projectID: {
				{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{groupEnt}},
				{SubscriptionTier: models.SKUFrontlineWorker, Location: models.LocationGlobal, Groups: []string{groupFL}},
			},
		})

		svc := reconcileNewTestService(idp, geminiClient, rm)
		resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

		require.NoError(t, err)
		assert.Equal(t, 1, resp.LicensesUnchanged)
		assert.Equal(t, 0, resp.LicensesRevoked)
		geminiClient.AssertNotCalled(t, "BatchUpdateUserLicenses")
		idp.AssertExpectations(t)

		records := reconcileParseLogLines(t, logBuf)
		var matched []map[string]any
		for _, r := range records {
			if r["msg"] == tierWithoutPoolWarnMsg {
				matched = append(matched, r)
			}
		}
		require.Len(t, matched, 1)
		assert.Equal(t, projectID, matched[0]["project_id"])
		assert.Equal(t, string(models.LocationGlobal), matched[0]["location"])
		assert.Equal(t, string(models.SKUFrontlineWorker), matched[0]["subscription_tier"])
		assert.Equal(t, "", matched[0]["subscription_id"])
	})

	t.Run("Downgrade retarget", func(t *testing.T) {
		logBuf := reconcileCaptureLogs(t, slog.LevelWarn)

		ctx := context.Background()
		idp := new(MockIdpClient)
		geminiClient := new(MockGeminiClient)
		rm := new(MockResourceManagerClient)

		const (
			projectID = "proj-retarget-nopool"
			groupPlus = "plus@example.com"
			groupEnt  = "ent@example.com"
			groupBiz  = "biz@example.com"
			userEmail = "bob@example.com"
		)

		plusPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "plus-pool-1")
		bizPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "biz-pool-1")
		// Index has Search & Assistant and Gemini Business, but NO Enterprise pool.
		idx := models.LicenseConfigIndex{
			{SKU: models.SKUSearchAndAssistant, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
				{Path: plusPath, SKU: models.SKUSearchAndAssistant, AllocatedCount: 100},
			},
			{SKU: models.SKUGeminiBusiness, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
				{Path: bizPath, SKU: models.SKUGeminiBusiness, AllocatedCount: 100},
			},
		}

		geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
		rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
		idp.On("ListMembers", mock.Anything, groupBiz, "").Return([]models.Member{
			{Email: userEmail, Type: models.MemberTypeUser},
		}, "", nil)
		idp.On("ListMembers", mock.Anything, groupEnt, "").Return([]models.Member{}, "", nil)
		idp.On("ListMembers", mock.Anything, groupPlus, "").Return([]models.Member{}, "", nil)
		geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
			{UserEmail: userEmail, LicenseConfigPath: plusPath, State: models.LicenseStateAssigned, LastLoginTime: reconcileFixedNow.AddDate(0, 0, -2)},
		}, "", nil)
		idp.On("HasMember", mock.Anything, groupPlus, userEmail).Return(false, nil).Once()
		idp.On("HasMember", mock.Anything, groupEnt, userEmail).Return(true, nil).Once()

		cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
			projectID: {
				{SubscriptionTier: models.SKUGeminiBusiness, Location: models.LocationGlobal, Groups: []string{groupBiz}},
				{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{groupEnt}},
				{SubscriptionTier: models.SKUSearchAndAssistant, Location: models.LocationGlobal, Groups: []string{groupPlus}},
			},
		})

		svc := reconcileNewTestService(idp, geminiClient, rm)
		resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

		require.NoError(t, err)
		assert.Equal(t, 1, resp.LicensesUnchanged)
		assert.Equal(t, 0, resp.LicensesDowngraded)
		geminiClient.AssertNotCalled(t, "BatchUpdateUserLicenses")
		idp.AssertExpectations(t)

		records := reconcileParseLogLines(t, logBuf)
		var matched []map[string]any
		for _, r := range records {
			if r["msg"] == tierWithoutPoolWarnMsg {
				matched = append(matched, r)
			}
		}
		require.Len(t, matched, 1)
		assert.Equal(t, string(models.SKUEnterprise), matched[0]["subscription_tier"])
		assert.Equal(t, string(models.LocationGlobal), matched[0]["location"])
	})

	t.Run("One WARN per tier", func(t *testing.T) {
		logBuf := reconcileCaptureLogs(t, slog.LevelWarn)

		ctx := context.Background()
		idp := new(MockIdpClient)
		geminiClient := new(MockGeminiClient)
		rm := new(MockResourceManagerClient)

		const (
			projectID = "proj-one-warn"
			groupEnt  = "ent@example.com"
			groupFL   = "fl@example.com"
			user1     = "pii-one@example.com"
			user2     = "pii-two@example.com"
		)

		entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
		idx := models.LicenseConfigIndex{
			{SKU: models.SKUEnterprise, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
				{Path: entPath, SKU: models.SKUEnterprise, AllocatedCount: 100},
			},
		}

		geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
		rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
		idp.On("ListMembers", mock.Anything, groupEnt, "").Return([]models.Member{}, "", nil)
		idp.On("ListMembers", mock.Anything, groupFL, "").Return([]models.Member{}, "", nil)

		recent := reconcileFixedNow.AddDate(0, 0, -2)
		geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
			{UserEmail: user1, LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
			{UserEmail: user2, LicenseConfigPath: entPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		}, "", nil)
		idp.On("HasMember", mock.Anything, groupEnt, user1).Return(false, nil).Once()
		idp.On("HasMember", mock.Anything, groupFL, user1).Return(true, nil).Once()
		idp.On("HasMember", mock.Anything, groupEnt, user2).Return(false, nil).Once()
		idp.On("HasMember", mock.Anything, groupFL, user2).Return(true, nil).Once()

		cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
			projectID: {
				{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{groupEnt}},
				{SubscriptionTier: models.SKUFrontlineWorker, Location: models.LocationGlobal, Groups: []string{groupFL}},
			},
		})

		svc := reconcileNewTestService(idp, geminiClient, rm)
		resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

		require.NoError(t, err)
		assert.Equal(t, 2, resp.LicensesUnchanged)
		assert.Equal(t, 0, resp.LicensesRevoked)
		geminiClient.AssertNotCalled(t, "BatchUpdateUserLicenses")
		idp.AssertExpectations(t)

		records := reconcileParseLogLines(t, logBuf)
		warnCount := 0
		for _, r := range records {
			if r["msg"] == tierWithoutPoolWarnMsg {
				warnCount++
			}
		}
		assert.Equal(t, 1, warnCount, "expected exactly one tier-without-pool WARN per tier per location")

		rawWarn := logBuf.String()
		assert.NotContains(t, rawWarn, user1, "user email must not appear in tier-without-pool WARN")
		assert.NotContains(t, rawWarn, user2, "user email must not appear in tier-without-pool WARN")
	})
}

func TestReconcileService_MultipleTargetTiersInOnePhase_OrderedByKey(t *testing.T) {
	ctx := context.Background()
	const (
		projectID = "proj-key-order"
		groupA    = "group-a@example.com"
		groupB    = "group-b@example.com"
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	bizPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "biz-pool-1")
	entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{groupA}},
			{SubscriptionTier: models.SKUGeminiBusiness, Location: models.LocationGlobal, Groups: []string{groupB}},
		},
	})

	runOnce := func() []string {
		idp := new(MockIdpClient)
		geminiClient := new(MockGeminiClient)
		rm := new(MockResourceManagerClient)

		geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
		rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
		idp.On("ListMembers", mock.Anything, groupA, "").Return([]models.Member{
			{Email: "a1@example.com", Type: models.MemberTypeUser},
		}, "", nil)
		idp.On("ListMembers", mock.Anything, groupB, "").Return([]models.Member{
			{Email: "b1@example.com", Type: models.MemberTypeUser},
		}, "", nil)
		geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{}, "", nil)

		var paths []string
		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.Anything).
			Run(func(args mock.Arguments) {
				batch := args.Get(3).([]models.LicenseUpdate)
				require.Len(t, batch, 1)
				paths = append(paths, batch[0].LicenseConfigPath)
			}).Return(nil)

		svc := reconcileNewTestService(idp, geminiClient, rm)
		resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})
		require.NoError(t, err)
		assert.Equal(t, 2, resp.LicensesGranted)
		return paths
	}

	want := []string{bizPath, entPath}
	for i := 0; i < 3; i++ {
		assert.Equal(t, want, runOnce())
	}
}

func TestReconcileService_DirectLaw_DowngradeFromUnmanagedPool(t *testing.T) {
	const (
		projectID = "proj-dl-unmanaged-down"
		subFL     = "sub-fl"
		subBiz    = "sub-biz"
		subEntX   = "sub-ent-x"
		groupFL   = "fl@example.com"
		groupBiz  = "biz@example.com"
		userEmail = "user@example.com"
	)

	pathFL := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, subFL)
	pathBiz := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, subBiz)
	pathEntX := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, subEntX)

	idx := models.LicenseConfigIndex{
		{SubscriptionID: subFL, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
			{Path: pathFL, SKU: models.SKUFrontlineWorker, AllocatedCount: 100},
		},
		{SubscriptionID: subBiz, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
			{Path: pathBiz, SKU: models.SKUGeminiBusiness, AllocatedCount: 100},
		},
		{SubscriptionID: subEntX, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
			{Path: pathEntX, SKU: models.SKUEnterprise, AllocatedCount: 100},
		},
	}

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUFrontlineWorker, SubscriptionID: reconcileStrPtr(subFL), Location: models.LocationGlobal, Groups: []string{groupFL}},
			{SubscriptionTier: models.SKUGeminiBusiness, SubscriptionID: reconcileStrPtr(subBiz), Location: models.LocationGlobal, Groups: []string{groupBiz}},
		},
	})

	tests := []struct {
		name         string
		hasMemberBiz bool
		wantPath     string
		wantSKU      models.SKU
	}{
		{
			name:         "HasMember true retargets to higher-priority config entry",
			hasMemberBiz: true,
			wantPath:     pathBiz,
			wantSKU:      models.SKUGeminiBusiness,
		},
		{
			name:         "HasMember false confirms downgrade to cached target",
			hasMemberBiz: false,
			wantPath:     pathFL,
			wantSKU:      models.SKUFrontlineWorker,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			idp := new(MockIdpClient)
			geminiClient := new(MockGeminiClient)
			rm := new(MockResourceManagerClient)

			geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, true).Return(idx, nil)
			rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
			idp.On("ListMembers", mock.Anything, groupFL, "").Return([]models.Member{
				{Email: userEmail, Type: models.MemberTypeUser},
			}, "", nil)
			idp.On("ListMembers", mock.Anything, groupBiz, "").Return([]models.Member{}, "", nil)
			geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
				{UserEmail: userEmail, LicenseConfigPath: pathEntX, State: models.LicenseStateAssigned, LastLoginTime: reconcileFixedNow.AddDate(0, 0, -2)},
			}, "", nil)
			idp.On("HasMember", mock.Anything, groupBiz, userEmail).Return(tc.hasMemberBiz, nil).Once()
			geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
				{UserEmail: userEmail, SKU: tc.wantSKU, Location: models.LocationGlobal, LicenseConfigPath: tc.wantPath, Action: models.LicenseActionGrant},
			}).Return(nil).Once()

			svc := reconcileNewTestService(idp, geminiClient, rm)
			resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{DirectLaw: reconcileBoolPtr(true)})

			require.NoError(t, err)
			assert.Equal(t, 1, resp.LicensesDowngraded)
			idp.AssertExpectations(t)
			geminiClient.AssertExpectations(t)
		})
	}
}

func TestReconcileService_ParseablePathNotInIndex_TreatedAsUnmanaged(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID = "proj-retired-pool"
		groupEnt  = "ent@example.com"
		nonMember = "nonmember@example.com"
		member    = "member@example.com"
	)

	idx := reconcileAutoIndex(reconcileTestProjectNumber, models.LocationGlobal)
	entPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
	retiredPath := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "retired-pool")

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, groupEnt, "").Return([]models.Member{
		{Email: member, Type: models.MemberTypeUser},
	}, "", nil)

	recent := reconcileFixedNow.AddDate(0, 0, -2)
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{
		{UserEmail: nonMember, LicenseConfigPath: retiredPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
		{UserEmail: member, LicenseConfigPath: retiredPath, State: models.LicenseStateAssigned, LastLoginTime: recent},
	}, "", nil)

	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
		{UserEmail: member, SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: entPath, Action: models.LicenseActionGrant},
	}).Return(nil).Once()

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{groupEnt}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, 1, resp.LicensesUnchanged)
	assert.Equal(t, 1, resp.LicensesUpgraded)
	assert.Equal(t, 0, resp.LicensesRevoked)
	idp.AssertNotCalled(t, "HasMember")
	geminiClient.AssertExpectations(t)
}

func TestReconcileService_DirectLaw_MissingSubscriptionPool_ErrorMessage(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID = "proj-dl-missing"
		subID     = "sub-missing"
		group     = "ent@example.com"
	)

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, true).
		Return(models.LicenseConfigIndex{}, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, group, "").Return([]models.Member{
		{Email: "alice@example.com", Type: models.MemberTypeUser},
	}, "", nil)

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, SubscriptionID: reconcileStrPtr(subID), Location: models.LocationGlobal, Groups: []string{group}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	_, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{DirectLaw: reconcileBoolPtr(true)})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "no licenseConfig found")
	assert.Contains(t, err.Error(), `Subscription "sub-missing"`)
	geminiClient.AssertNotCalled(t, "ListUserLicenses")
	geminiClient.AssertNotCalled(t, "BatchUpdateUserLicenses")
}

func TestReconcileService_ExhaustedPoolSkippedForLaterChunks(t *testing.T) {
	ctx := context.Background()
	idp := new(MockIdpClient)
	geminiClient := new(MockGeminiClient)
	rm := new(MockResourceManagerClient)

	const (
		projectID = "proj-skip-exhausted"
		group     = "large@example.com"
		total     = 150
	)

	pool1 := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-1")
	pool2 := reconcilePoolPath(reconcileTestProjectNumber, models.LocationGlobal, "ent-pool-2")
	idx := models.LicenseConfigIndex{
		{SKU: models.SKUEnterprise, ProjectNumber: reconcileTestProjectNumber, Location: models.LocationGlobal}: {
			{Path: pool1, SKU: models.SKUEnterprise, AllocatedCount: 50},
			{Path: pool2, SKU: models.SKUEnterprise, AllocatedCount: 200},
		},
	}

	members := make([]models.Member, total)
	for i := range members {
		members[i] = models.Member{Email: fmt.Sprintf("u%03d@example.com", i), Type: models.MemberTypeUser}
	}

	geminiClient.On("FetchLicenseConfigIndex", mock.Anything, reconcileBillingAccount, false).Return(idx, nil)
	rm.On("ResolveProjectNumber", mock.Anything, projectID).Return(reconcileTestProjectNumber, nil)
	idp.On("ListMembers", mock.Anything, group, "").Return(members, "", nil)
	geminiClient.On("ListUserLicenses", mock.Anything, projectID, models.LocationGlobal, "").Return([]models.UserLicense{}, "", nil)

	// Chunk 1 (u000-u099) on pool1 returns ErrLicensesExhausted.
	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.MatchedBy(func(u []models.LicenseUpdate) bool {
		return len(u) == 100 && u[0].LicenseConfigPath == pool1 && u[0].UserEmail == "u000@example.com"
	})).Return(models.ErrLicensesExhausted).Once()

	// Usage stats fetched exactly once for pool1.
	geminiClient.On("FetchLicenseUsageStats", mock.Anything, reconcileTestProjectNumber, models.LocationGlobal).
		Return(map[string]int64{pool1: 0, pool2: 0}, nil).Once()

	// 1-by-1 on pool1: u000-u049 succeed, u050 hits ErrLicensesExhausted.
	for i := 0; i < 50; i++ {
		email := fmt.Sprintf("u%03d@example.com", i)
		geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
			{UserEmail: email, SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: pool1, Action: models.LicenseActionGrant},
		}).Return(nil).Once()
	}
	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, []models.LicenseUpdate{
		{UserEmail: "u050@example.com", SKU: models.SKUEnterprise, Location: models.LocationGlobal, LicenseConfigPath: pool1, Action: models.LicenseActionGrant},
	}).Return(models.ErrLicensesExhausted).Once()

	// Expect a single batch of 100 users (u050-u149) sent directly to pool2, and no pool1 writes for u100-u149.
	var pool2Batches [][]models.LicenseUpdate
	geminiClient.On("BatchUpdateUserLicenses", mock.Anything, projectID, models.LocationGlobal, mock.MatchedBy(func(u []models.LicenseUpdate) bool {
		return len(u) > 0 && u[0].LicenseConfigPath == pool2
	})).Run(func(args mock.Arguments) {
		b := args.Get(3).([]models.LicenseUpdate)
		cp := make([]models.LicenseUpdate, len(b))
		copy(cp, b)
		pool2Batches = append(pool2Batches, cp)
	}).Return(nil).Once()

	cfg := reconcileTestConfig(30, map[string]config.ProjectConfig{
		projectID: {
			{SubscriptionTier: models.SKUEnterprise, Location: models.LocationGlobal, Groups: []string{group}},
		},
	})

	svc := reconcileNewTestService(idp, geminiClient, rm)
	resp, err := svc.Run(ctx, cfg, dto.SyncReconcileRequest{})

	require.NoError(t, err)
	assert.Equal(t, 150, resp.LicensesGranted)
	assert.Equal(t, 0, resp.LicensesSoftFailed)
	geminiClient.AssertNumberOfCalls(t, "FetchLicenseUsageStats", 1)

	require.Len(t, pool2Batches, 1)
	require.Len(t, pool2Batches[0], 100)
	assert.Equal(t, "u050@example.com", pool2Batches[0][0].UserEmail)
	assert.Equal(t, "u149@example.com", pool2Batches[0][99].UserEmail)
	geminiClient.AssertExpectations(t)
}
