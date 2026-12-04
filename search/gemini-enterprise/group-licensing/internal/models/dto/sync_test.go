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

package dto

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func boolPtr(v bool) *bool { return &v }

func TestSyncAddRequest_Validate(t *testing.T) {
	tests := []struct {
		name    string
		req     SyncAddRequest
		wantErr bool
	}{
		{
			name:    "zero value is valid",
			req:     SyncAddRequest{},
			wantErr: false,
		},
		{
			name:    "dry_run true is valid",
			req:     SyncAddRequest{DryRun: boolPtr(true)},
			wantErr: false,
		},
		{
			name:    "dry_run false is valid",
			req:     SyncAddRequest{DryRun: boolPtr(false)},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestSyncRemoveRequest_Validate(t *testing.T) {
	tests := []struct {
		name    string
		req     SyncRemoveRequest
		wantErr bool
	}{
		{
			name:    "zero value is valid",
			req:     SyncRemoveRequest{},
			wantErr: false,
		},
		{
			name:    "dry_run true is valid",
			req:     SyncRemoveRequest{DryRun: boolPtr(true)},
			wantErr: false,
		},
		{
			name:    "dry_run false is valid",
			req:     SyncRemoveRequest{DryRun: boolPtr(false)},
			wantErr: false,
		},
		{
			name:    "gc_skip_group_eval true is valid",
			req:     SyncRemoveRequest{GCSkipGroupEval: boolPtr(true)},
			wantErr: false,
		},
		{
			name:    "gc_group_caching_mode true is valid",
			req:     SyncRemoveRequest{GCGroupCachingMode: boolPtr(true)},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestSyncAddResponse_HasRequestID(t *testing.T) {
	resp := SyncAddResponse{RequestID: "req-123"}
	assert.Equal(t, "req-123", resp.RequestID)
}

func TestSyncRemoveResponse_HasRequestID(t *testing.T) {
	resp := SyncRemoveResponse{RequestID: "req-456"}
	assert.Equal(t, "req-456", resp.RequestID)
}

// TestSyncAddResponse_ZeroValue ensures the zero value of SyncAddResponse is
// a safe, usable default (dry_run defaults to false, counts default to 0).
func TestSyncAddResponse_ZeroValue(t *testing.T) {
	var resp SyncAddResponse
	assert.False(t, resp.DryRun)
	assert.Equal(t, 0, resp.LicensesGranted)
	assert.Equal(t, 0, resp.GroupsProcessed)
}

// TestSyncRemoveResponse_ZeroValue ensures the zero value of SyncRemoveResponse
// is a safe, usable default.
func TestSyncRemoveResponse_ZeroValue(t *testing.T) {
	var resp SyncRemoveResponse
	assert.False(t, resp.DryRun)
	assert.False(t, resp.GCSkipGroupEval)
	assert.False(t, resp.GCGroupCachingMode)
	assert.Equal(t, 0, resp.LicensesRevoked)
	assert.Equal(t, 0, resp.UsersEvaluated)
}

func TestSyncReconcileRequest_Validate(t *testing.T) {
	tests := []struct {
		name    string
		req     SyncReconcileRequest
		wantErr bool
	}{
		{
			name:    "zero value is valid",
			req:     SyncReconcileRequest{},
			wantErr: false,
		},
		{
			name:    "dry_run true is valid",
			req:     SyncReconcileRequest{DryRun: boolPtr(true)},
			wantErr: false,
		},
		{
			name:    "dry_run false is valid",
			req:     SyncReconcileRequest{DryRun: boolPtr(false)},
			wantErr: false,
		},
		{
			name:    "direct_law true is valid",
			req:     SyncReconcileRequest{DirectLaw: boolPtr(true)},
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestSyncReconcileResponse_HasRequestID(t *testing.T) {
	resp := SyncReconcileResponse{RequestID: "req-789"}
	assert.Equal(t, "req-789", resp.RequestID)
}

// TestSyncReconcileResponse_ZeroValue ensures the zero value of
// SyncReconcileResponse is a safe, usable default.
func TestSyncReconcileResponse_ZeroValue(t *testing.T) {
	var resp SyncReconcileResponse
	assert.False(t, resp.DryRun)
	assert.False(t, resp.DirectLaw)
	assert.Equal(t, 0, resp.LicensesGranted)
	assert.Equal(t, 0, resp.LicensesSoftFailed)
	assert.Equal(t, 0, resp.GroupsProcessed)
	assert.Equal(t, 0, resp.LicensesRevoked)
	assert.Equal(t, 0, resp.LicensesRevokedStale)
	assert.Equal(t, 0, resp.LicensesRevokedUnentitled)
	assert.Equal(t, 0, resp.LicensesRegrantedWhileStale)
	assert.Equal(t, 0, resp.UsersEvaluated)
	assert.Equal(t, 0, resp.LicensesDowngraded)
	assert.Equal(t, 0, resp.LicensesUpgraded)
	assert.Equal(t, 0, resp.LicensesHeldBackStale)
	assert.Equal(t, 0, resp.LicensesUnchanged)
}
