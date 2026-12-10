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
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/GoogleCloudPlatform/generative-ai/search/gemini-enterprise/group-licensing/internal/config"
	"github.com/GoogleCloudPlatform/generative-ai/search/gemini-enterprise/group-licensing/internal/middleware"
	"github.com/GoogleCloudPlatform/generative-ai/search/gemini-enterprise/group-licensing/internal/models"
	"github.com/GoogleCloudPlatform/generative-ai/search/gemini-enterprise/group-licensing/internal/models/dto"
	"github.com/GoogleCloudPlatform/generative-ai/search/gemini-enterprise/group-licensing/internal/ports"
)

const (
	externalModificationWarnMsg = "Another system or admin is editing license assignments; therefore, Reconcile's system behavior may deviate from documentation or expectations"
	tierWithoutPoolWarnMsg      = "configured tier has no license pool; leaving matching licenses unchanged"
)

// ReconcileService implements the "reconcile" workflow: on each run it brings
// every configured Google Cloud project and location to the desired state
// described by entitlements.json in strict order: revokes -> downgrades ->
// upgrades -> new grants.
//
// This service is self-contained and intentionally does not depend on any
// helpers or types defined in joiner.go or gc.go.
type ReconcileService struct {
	idp          ports.IdpClient
	geminiClient ports.GeminiClient
	rm           ports.ResourceManagerClient
	nowFunc      func() time.Time
}

// NewReconcileService constructs a ReconcileService wired to the supplied port
// implementations. Logging is provided per-request via middleware.LoggerFromContext.
func NewReconcileService(idp ports.IdpClient, geminiClient ports.GeminiClient, rm ports.ResourceManagerClient) *ReconcileService {
	return &ReconcileService{
		idp:          idp,
		geminiClient: geminiClient,
		rm:           rm,
		nowFunc:      time.Now,
	}
}

// reconcileCachedMember stores a USER group member's normalized address for
// case-insensitive matching alongside the exact raw email returned by Cloud
// Identity (used when creating brand-new license records).
type reconcileCachedMember struct {
	normEmail string
	rawEmail  string
}

// reconcileGroupCache maps a normalized (lowercased, trimmed) group email to
// its deduplicated USER members. It is populated lazily and shared across all
// projects and locations in a single run.
type reconcileGroupCache map[string][]reconcileCachedMember

// reconcilePoolID identifies a licenseConfig pool independent of whether the
// resource path uses a project ID or numeric project number.
type reconcilePoolID struct {
	location models.Location
	id       string
}

// reconcilePoolMeta describes a licenseConfig pool known to LicenseConfigIndex
// for the current project number and location.
type reconcilePoolMeta struct {
	key         models.LicenseConfigKey
	sku         models.SKU
	managed     bool
	configOrder int // latest index in location's config entries when managed; -1 when unmanaged
}

// reconcileTarget represents a user's resolved target entitlement in a single
// location.
type reconcileTarget struct {
	key         models.LicenseConfigKey
	sku         models.SKU
	configOrder int
	rawEmail    string
}

// reconcilePriorityEntry represents a configured project entry for a location
// ordered for priority-aware HasMember fallback checks.
type reconcilePriorityEntry struct {
	key         models.LicenseConfigKey
	sku         models.SKU
	configOrder int
	groups      []string
}

// reconcileMoveCandidate represents an assigned license queued for a tier move.
type reconcileMoveCandidate struct {
	normEmail string
	userEmail string // exact stored UserPrincipal from UserLicense
	held      reconcilePoolMeta
	target    reconcileTarget
}

// reconcileGrantItem is a move or new-grant operation ready to be grouped by
// target key, sorted deterministically, and flushed across pools.
type reconcileGrantItem struct {
	normEmail string
	userEmail string
	target    reconcileTarget
}

// reconcileNonAssignedRecord tracks an existing non-assigned license record
// seen during ListUserLicenses so new grants reuse its immutable UserPrincipal
// and hold back stale users.
type reconcileNonAssignedRecord struct {
	userPrincipal string
	stale         bool
}

// reconcileProjectStats aggregates metrics for a single project (across all of
// its configured locations).
type reconcileProjectStats struct {
	licensesGranted             int
	licensesSoftFailed          int
	groupsProcessed             int
	licensesRevokedStale        int
	licensesRevokedUnentitled   int
	licensesRegrantedWhileStale int
	usersEvaluated              int
	licensesDowngraded          int
	licensesUpgraded            int
	licensesHeldBackStale       int
	licensesUnchanged           int
	grantedByTier               map[models.SKU]int
}

func (st *reconcileProjectStats) licensesRevoked() int {
	return st.licensesRevokedStale + st.licensesRevokedUnentitled
}

// Run executes the reconcile workflow against the provided configuration.
func (s *ReconcileService) Run(ctx context.Context, cfg *config.EntitlementConfig, req dto.SyncReconcileRequest) (dto.SyncReconcileResponse, error) {
	if err := ctx.Err(); err != nil {
		return dto.SyncReconcileResponse{}, fmt.Errorf("context cancelled: %w", err)
	}

	logger := middleware.LoggerFromContext(ctx)
	dryRun := false
	if req.DryRun != nil {
		dryRun = *req.DryRun
	}
	directLaw := false
	if req.DirectLaw != nil {
		directLaw = *req.DirectLaw
	}

	licenseIndex, err := s.geminiClient.FetchLicenseConfigIndex(ctx, cfg.BillingAccountID, directLaw)
	if err != nil {
		return dto.SyncReconcileResponse{}, fmt.Errorf("fetching license config index: %w", err)
	}

	// Iterate projects in deterministic sorted order.
	sortedProjects := slices.SortedFunc(maps.Keys(cfg.Projects), cmp.Compare[string])

	// Resolve all configured project IDs to numeric project numbers once.
	projectNumbers := make(map[string]string, len(sortedProjects))
	for _, projectID := range sortedProjects {
		if err := ctx.Err(); err != nil {
			return dto.SyncReconcileResponse{}, fmt.Errorf("context cancelled: %w", err)
		}
		number, err := s.rm.ResolveProjectNumber(ctx, projectID)
		if err != nil {
			return dto.SyncReconcileResponse{}, fmt.Errorf("resolving project number for %q: %w", projectID, err)
		}
		projectNumbers[projectID] = number
	}

	// Capture run reference clock once so staleness evaluation is consistent
	// across revocations and new grants.
	now := s.nowFunc()
	start := time.Now()

	logger.InfoContext(ctx, "reconcile workflow starting",
		slog.Int("project_count", len(sortedProjects)),
		slog.Int("staleness_threshold_days", cfg.Settings.StalenessThresholdDays),
		slog.Bool("dry_run", dryRun),
		slog.Bool("direct_law_mode", directLaw),
	)

	groupCache := make(reconcileGroupCache)
	var totals reconcileProjectStats

	for _, projectID := range sortedProjects {
		projectCfg := cfg.Projects[projectID]
		st, err := s.processProject(
			ctx,
			projectID,
			projectNumbers[projectID],
			projectCfg,
			licenseIndex,
			cfg.Settings.StalenessThresholdDays,
			now,
			dryRun,
			directLaw,
			groupCache,
		)
		if err != nil {
			logger.ErrorContext(ctx, "reconcile workflow failed",
				slog.String("project_id", projectID),
				slog.Any("error", err),
				slog.Int("licenses_granted_before_failure", totals.licensesGranted),
				slog.Int("licenses_revoked_before_failure", totals.licensesRevoked()),
				slog.Int("groups_processed_before_failure", totals.groupsProcessed),
				slog.Int("users_evaluated_before_failure", totals.usersEvaluated),
			)
			return dto.SyncReconcileResponse{}, err
		}

		totals.licensesGranted += st.licensesGranted
		totals.licensesSoftFailed += st.licensesSoftFailed
		totals.groupsProcessed += st.groupsProcessed
		totals.licensesRevokedStale += st.licensesRevokedStale
		totals.licensesRevokedUnentitled += st.licensesRevokedUnentitled
		totals.licensesRegrantedWhileStale += st.licensesRegrantedWhileStale
		totals.usersEvaluated += st.usersEvaluated
		totals.licensesDowngraded += st.licensesDowngraded
		totals.licensesUpgraded += st.licensesUpgraded
		totals.licensesHeldBackStale += st.licensesHeldBackStale
		totals.licensesUnchanged += st.licensesUnchanged

		if st.licensesRegrantedWhileStale > 0 {
			logger.WarnContext(ctx, externalModificationWarnMsg,
				slog.String("project_id", projectID),
				slog.Int("licenses_regranted_while_stale", st.licensesRegrantedWhileStale),
			)
		}

		args := []any{
			slog.String("project_id", projectID),
			slog.Int("licenses_granted", st.licensesGranted),
		}
		sortedSKUs := slices.SortedFunc(maps.Keys(st.grantedByTier), func(a, b models.SKU) int {
			return cmp.Compare(string(a), string(b))
		})
		for _, sku := range sortedSKUs {
			if count := st.grantedByTier[sku]; count > 0 {
				key := "licenses_granted_" + strings.ToLower(strings.TrimPrefix(string(sku), "SUBSCRIPTION_TIER_"))
				args = append(args, slog.Int(key, count))
			}
		}
		args = append(args,
			slog.Int("licenses_soft_failed", st.licensesSoftFailed),
			slog.Int("groups_processed", st.groupsProcessed),
			slog.Int("licenses_revoked", st.licensesRevoked()),
			slog.Int("licenses_revoked_stale", st.licensesRevokedStale),
			slog.Int("licenses_revoked_unentitled", st.licensesRevokedUnentitled),
			slog.Int("licenses_regranted_while_stale", st.licensesRegrantedWhileStale),
			slog.Int("users_evaluated", st.usersEvaluated),
			slog.Int("licenses_downgraded", st.licensesDowngraded),
			slog.Int("licenses_upgraded", st.licensesUpgraded),
			slog.Int("licenses_held_back_stale", st.licensesHeldBackStale),
			slog.Int("licenses_unchanged", st.licensesUnchanged),
			slog.Bool("dry_run", dryRun),
			slog.Bool("direct_law_mode", directLaw),
		)
		logger.InfoContext(ctx, "project processed", args...)
	}

	elapsed := time.Since(start).Milliseconds()
	logger.InfoContext(ctx, "reconcile workflow complete",
		slog.Int64("duration_ms", elapsed),
		slog.Int("licenses_granted", totals.licensesGranted),
		slog.Int("licenses_soft_failed", totals.licensesSoftFailed),
		slog.Int("groups_processed", totals.groupsProcessed),
		slog.Int("licenses_revoked", totals.licensesRevoked()),
		slog.Int("licenses_revoked_stale", totals.licensesRevokedStale),
		slog.Int("licenses_revoked_unentitled", totals.licensesRevokedUnentitled),
		slog.Int("licenses_regranted_while_stale", totals.licensesRegrantedWhileStale),
		slog.Int("users_evaluated", totals.usersEvaluated),
		slog.Int("licenses_downgraded", totals.licensesDowngraded),
		slog.Int("licenses_upgraded", totals.licensesUpgraded),
		slog.Int("licenses_held_back_stale", totals.licensesHeldBackStale),
		slog.Int("licenses_unchanged", totals.licensesUnchanged),
		slog.Bool("dry_run", dryRun),
		slog.Bool("direct_law_mode", directLaw),
	)

	return dto.SyncReconcileResponse{
		LicensesGranted:             totals.licensesGranted,
		LicensesSoftFailed:          totals.licensesSoftFailed,
		GroupsProcessed:             totals.groupsProcessed,
		LicensesRevoked:             totals.licensesRevoked(),
		LicensesRevokedStale:        totals.licensesRevokedStale,
		LicensesRevokedUnentitled:   totals.licensesRevokedUnentitled,
		LicensesRegrantedWhileStale: totals.licensesRegrantedWhileStale,
		UsersEvaluated:              totals.usersEvaluated,
		LicensesDowngraded:          totals.licensesDowngraded,
		LicensesUpgraded:            totals.licensesUpgraded,
		LicensesHeldBackStale:       totals.licensesHeldBackStale,
		LicensesUnchanged:           totals.licensesUnchanged,
		DryRun:                      dryRun,
		DirectLaw:                   directLaw,
	}, nil
}

// processProject reconciles each distinct configured location in a single
// Google Cloud project.
func (s *ReconcileService) processProject(
	ctx context.Context,
	projectID, projectNumber string,
	projectCfg config.ProjectConfig,
	licenseIndex models.LicenseConfigIndex,
	thresholdDays int,
	now time.Time,
	dryRun, directLaw bool,
	groupCache reconcileGroupCache,
) (reconcileProjectStats, error) {
	stats := reconcileProjectStats{
		grantedByTier: make(map[models.SKU]int),
	}

	// Preserve distinct configured locations in config order.
	seenLoc := make(map[models.Location]bool)
	var locations []models.Location
	entriesByLoc := make(map[models.Location][]config.ProjectEntry)
	for _, entry := range projectCfg {
		if !seenLoc[entry.Location] {
			seenLoc[entry.Location] = true
			locations = append(locations, entry.Location)
		}
		entriesByLoc[entry.Location] = append(entriesByLoc[entry.Location], entry)
	}

	// Step 1: resolve and verify targets for every location before any license
	// is read or written for the project.
	entitlementsByLoc := make(map[models.Location]map[string]reconcileTarget, len(locations))
	for _, location := range locations {
		entitlements, err := s.resolveLocationTargets(
			ctx,
			projectID,
			projectNumber,
			location,
			entriesByLoc[location],
			licenseIndex,
			directLaw,
			groupCache,
			&stats,
		)
		if err != nil {
			return reconcileProjectStats{}, err
		}
		entitlementsByLoc[location] = entitlements
	}

	// Steps 2-5: reconcile each location in config order.
	for _, location := range locations {
		if err := s.processLocation(
			ctx,
			projectID,
			projectNumber,
			location,
			entriesByLoc[location],
			entitlementsByLoc[location],
			licenseIndex,
			thresholdDays,
			now,
			dryRun,
			directLaw,
			&stats,
		); err != nil {
			return reconcileProjectStats{}, err
		}
	}

	return stats, nil
}

// resolveLocationTargets executes step 1 for one (project, location): builds
// the entitlement map from the run-scoped group cache (highest SKU precedence
// in automatic mode; last listed entry in direct-law mode), increments
// stats.groupsProcessed per configured group reference, and verifies every
// referenced target key resolves to at least one pool in licenseIndex.
func (s *ReconcileService) resolveLocationTargets(
	ctx context.Context,
	projectID, projectNumber string,
	location models.Location,
	locEntries []config.ProjectEntry,
	licenseIndex models.LicenseConfigIndex,
	directLaw bool,
	groupCache reconcileGroupCache,
	stats *reconcileProjectStats,
) (map[string]reconcileTarget, error) {
	entitlements := make(map[string]reconcileTarget)
	for idx, entry := range locEntries {
		key := reconcileKeyForEntry(entry, projectNumber, directLaw)
		for _, groupEmail := range entry.Groups {
			members, err := s.ensureGroupCached(ctx, projectID, groupEmail, groupCache)
			if err != nil {
				return nil, err
			}
			stats.groupsProcessed++

			for _, m := range members {
				if directLaw {
					entitlements[m.normEmail] = reconcileTarget{
						key:         key,
						sku:         entry.SubscriptionTier,
						configOrder: idx,
						rawEmail:    m.rawEmail,
					}
					continue
				}
				existing, seen := entitlements[m.normEmail]
				if !seen || entry.SubscriptionTier.HasHigherPrecedenceThan(existing.sku) {
					entitlements[m.normEmail] = reconcileTarget{
						key:         key,
						sku:         entry.SubscriptionTier,
						configOrder: idx,
						rawEmail:    m.rawEmail,
					}
				}
			}
		}
	}

	checkedKeys := make(map[models.LicenseConfigKey]bool)
	for _, target := range entitlements {
		if checkedKeys[target.key] {
			continue
		}
		checkedKeys[target.key] = true
		if err := reconcileRequirePool(projectID, location, target, licenseIndex, directLaw); err != nil {
			return nil, err
		}
	}

	return entitlements, nil
}

// processLocation runs steps 2-5 of the reconcile pipeline for one (project,
// location) using precomputed entitlements:
//  2. Scan ListUserLicenses and flush revocations per page.
//  3. Confirm cached downgrades with tier-aware HasMember and apply downgrades in batches.
//  4. Apply queued upgrades in batches.
//  5. Apply new grants in batches (skipped if license listing hit MaxPagesPerGroup).
func (s *ReconcileService) processLocation(
	ctx context.Context,
	projectID, projectNumber string,
	location models.Location,
	locEntries []config.ProjectEntry,
	entitlements map[string]reconcileTarget,
	licenseIndex models.LicenseConfigIndex,
	thresholdDays int,
	now time.Time,
	dryRun, directLaw bool,
	stats *reconcileProjectStats,
) error {
	// Build pool lookup (location, licenseConfigID) -> metadata for this project
	// number and location, plus priority-ordered entries for HasMember fallbacks.
	poolLookup := reconcileBuildPoolLookup(projectNumber, location, locEntries, licenseIndex, directLaw)
	priorityEntries := reconcileBuildPriorityEntries(locEntries, projectNumber, directLaw)

	warnedMissingPool := make(map[models.LicenseConfigKey]bool)
	warnMissingPoolOnce := func(target reconcileTarget) {
		if warnedMissingPool[target.key] {
			return
		}
		warnedMissingPool[target.key] = true
		middleware.LoggerFromContext(ctx).WarnContext(ctx, tierWithoutPoolWarnMsg,
			slog.String("project_id", projectID),
			slog.String("location", string(location)),
			slog.String("subscription_tier", string(target.sku)),
			slog.String("subscription_id", target.key.SubscriptionID),
		)
	}

	// Step 2: Scan ListUserLicenses and flush revocations per page.
	hasAssigned := make(map[string]bool)
	revokedInRun := make(map[string]bool)
	nonAssigned := make(map[string]reconcileNonAssignedRecord)
	var unconfirmedDowngrades []reconcileMoveCandidate
	var confirmedDowngrades []reconcileGrantItem
	var queuedUpgrades []reconcileGrantItem

	var pageToken string
	var pageCount int
	var licenseListTruncated bool

	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("context cancelled: %w", err)
		}
		if pageCount >= models.MaxPagesPerGroup {
			middleware.LoggerFromContext(ctx).WarnContext(ctx,
				"license listing exceeded page limit, truncating",
				slog.String("project_id", projectID),
				slog.String("location", string(location)),
				slog.Int("max_pages", models.MaxPagesPerGroup),
			)
			licenseListTruncated = true
			break
		}
		pageCount++

		licenses, next, err := s.geminiClient.ListUserLicenses(ctx, projectID, location, pageToken)
		if err != nil {
			return fmt.Errorf("project %q listing licenses: %w", projectID, err)
		}

		var pageRevocations []models.LicenseUpdate

		for _, license := range licenses {
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("context cancelled: %w", err)
			}

			normEmail := reconcileNormalizeEmail(license.UserEmail)

			if license.State == models.LicenseStateRevoked {
				if _, entitled := entitlements[normEmail]; entitled {
					nonAssigned[normEmail] = reconcileNonAssignedRecord{
						userPrincipal: license.UserEmail,
						stale:         reconcileIsStale(license, thresholdDays, now),
					}
				}
				continue
			}

			stats.usersEvaluated++
			hasAssigned[normEmail] = true

			// Row 1: Stale assigned license (managed or unmanaged) -> revoke.
			if reconcileIsStale(license, thresholdDays, now) {
				pageRevocations = append(pageRevocations, models.LicenseUpdate{
					UserEmail:         license.UserEmail,
					LicenseConfigPath: license.LicenseConfigPath,
					Action:            models.LicenseActionRevoke,
				})
				stats.licensesRevokedStale++
				revokedInRun[normEmail] = true

				lastSeen := reconcileLastSeen(license)
				if !lastSeen.IsZero() && !license.UpdateTime.IsZero() && license.UpdateTime.After(lastSeen.AddDate(0, 0, thresholdDays)) {
					stats.licensesRegrantedWhileStale++
				}
				continue
			}

			held := reconcileLookupPool(license.LicenseConfigPath, poolLookup)

			if target, inCache := entitlements[normEmail]; inCache {
				// Row 2: Already correct (any pool of the user's target key) -> no write.
				if held.managed && held.key == target.key {
					stats.licensesUnchanged++
					continue
				}

				// Row 3: Cached downgrade -> queue for tier-aware HasMember confirmation.
				if reconcileIsDowngrade(held, target, directLaw) {
					unconfirmedDowngrades = append(unconfirmedDowngrades, reconcileMoveCandidate{
						normEmail: normEmail,
						userEmail: license.UserEmail,
						held:      held,
						target:    target,
					})
					continue
				}

				// Row 4: Cached upgrade -> queue for batched upgrade.
				queuedUpgrades = append(queuedUpgrades, reconcileGrantItem{
					normEmail: normEmail,
					userEmail: license.UserEmail,
					target:    target,
				})
				continue
			}

			// Row 5: Cache miss on a managed pool -> priority-ordered HasMember check.
			if held.managed {
				matchedTarget, invalidKey, err := s.checkCacheMissManaged(ctx, license, priorityEntries)
				if err != nil {
					return fmt.Errorf("project %q evaluating license: %w", projectID, err)
				}
				if invalidKey {
					// Skipped on ErrInvalidMemberKey: no revoke, no move, not counted as unchanged.
					continue
				}
				if matchedTarget == nil {
					pageRevocations = append(pageRevocations, models.LicenseUpdate{
						UserEmail:         license.UserEmail,
						LicenseConfigPath: license.LicenseConfigPath,
						Action:            models.LicenseActionRevoke,
					})
					stats.licensesRevokedUnentitled++
					revokedInRun[normEmail] = true
					continue
				}
				if matchedTarget.key == held.key {
					stats.licensesUnchanged++
					continue
				}
				if len(licenseIndex[matchedTarget.key]) == 0 {
					stats.licensesUnchanged++
					warnMissingPoolOnce(*matchedTarget)
					continue
				}
				item := reconcileGrantItem{
					normEmail: normEmail,
					userEmail: license.UserEmail,
					target:    *matchedTarget,
				}
				if reconcileIsDowngrade(held, *matchedTarget, directLaw) {
					confirmedDowngrades = append(confirmedDowngrades, item)
				} else {
					queuedUpgrades = append(queuedUpgrades, item)
				}
				continue
			}

			// Row 6: Cache miss on an unmanaged pool -> leave untouched.
			stats.licensesUnchanged++
		}

		if len(pageRevocations) > 0 && !dryRun {
			for _, chunk := range reconcileChunkUpdates(pageRevocations, models.MaxBatchSize) {
				if err := s.geminiClient.BatchUpdateUserLicenses(ctx, projectID, location, chunk); err != nil {
					return fmt.Errorf("project %q batch revoke: %w", projectID, err)
				}
				middleware.LoggerFromContext(ctx).DebugContext(ctx, "batch revoked",
					slog.String("project_id", projectID),
					slog.Int("count", len(chunk)),
				)
			}
		}

		if next == "" {
			break
		}
		pageToken = next
	}

	// Step 3: Confirm cached downgrades with tier-aware HasMember, then apply all
	// confirmed downgrades in batches.
	for _, cand := range unconfirmedDowngrades {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("context cancelled: %w", err)
		}
		finalTarget, cancelDowngrade, invalidKey, err := s.confirmDowngrade(ctx, cand, priorityEntries, directLaw)
		if err != nil {
			return fmt.Errorf("project %q confirming downgrade: %w", projectID, err)
		}
		if invalidKey {
			continue
		}
		if cancelDowngrade {
			stats.licensesUnchanged++
			continue
		}
		if len(licenseIndex[finalTarget.key]) == 0 {
			stats.licensesUnchanged++
			warnMissingPoolOnce(finalTarget)
			continue
		}
		confirmedDowngrades = append(confirmedDowngrades, reconcileGrantItem{
			normEmail: cand.normEmail,
			userEmail: cand.userEmail,
			target:    finalTarget,
		})
	}

	if len(confirmedDowngrades) > 0 {
		downgraded, softFailed, err := s.applyGrantsByKey(
			ctx, projectID, projectNumber, location, confirmedDowngrades, licenseIndex, dryRun, directLaw, stats.grantedByTier,
		)
		if err != nil {
			return fmt.Errorf("project %q batch downgrade: %w", projectID, err)
		}
		stats.licensesDowngraded += downgraded
		stats.licensesSoftFailed += softFailed
	}

	// Step 4: Apply queued upgrades in batches.
	if len(queuedUpgrades) > 0 {
		upgraded, softFailed, err := s.applyGrantsByKey(
			ctx, projectID, projectNumber, location, queuedUpgrades, licenseIndex, dryRun, directLaw, stats.grantedByTier,
		)
		if err != nil {
			return fmt.Errorf("project %q batch upgrade: %w", projectID, err)
		}
		stats.licensesUpgraded += upgraded
		stats.licensesSoftFailed += softFailed
	}

	// Step 5: Apply new grants in batches (skipped if license listing was truncated).
	if !licenseListTruncated {
		var newGrants []reconcileGrantItem
		for normEmail, target := range entitlements {
			if hasAssigned[normEmail] || revokedInRun[normEmail] {
				continue
			}
			if rec, exists := nonAssigned[normEmail]; exists {
				if rec.stale {
					stats.licensesHeldBackStale++
					continue
				}
				newGrants = append(newGrants, reconcileGrantItem{
					normEmail: normEmail,
					userEmail: rec.userPrincipal,
					target:    target,
				})
				continue
			}
			newGrants = append(newGrants, reconcileGrantItem{
				normEmail: normEmail,
				userEmail: target.rawEmail,
				target:    target,
			})
		}

		if len(newGrants) > 0 {
			granted, softFailed, err := s.applyGrantsByKey(
				ctx, projectID, projectNumber, location, newGrants, licenseIndex, dryRun, directLaw, stats.grantedByTier,
			)
			if err != nil {
				return fmt.Errorf("project %q batch grant: %w", projectID, err)
			}
			stats.licensesGranted += granted
			stats.licensesSoftFailed += softFailed
		}
	}

	return nil
}

// ensureGroupCached returns the cached USER members for groupEmail, listing and
// caching them via IdpClient.ListMembers on first access during the run.
func (s *ReconcileService) ensureGroupCached(
	ctx context.Context,
	projectID, groupEmail string,
	groupCache reconcileGroupCache,
) ([]reconcileCachedMember, error) {
	normGroup := reconcileNormalizeEmail(groupEmail)
	if cached, ok := groupCache[normGroup]; ok {
		return cached, nil
	}

	var result []reconcileCachedMember
	seen := make(map[string]bool)
	var pageToken string
	var pageCount int

	for {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("context cancelled: %w", err)
		}
		if pageCount >= models.MaxPagesPerGroup {
			middleware.LoggerFromContext(ctx).WarnContext(ctx,
				"group member enumeration exceeded page limit, truncating",
				slog.String("project_id", projectID),
				slog.String("group_email", groupEmail),
				slog.Int("max_pages", models.MaxPagesPerGroup),
			)
			break
		}
		pageCount++

		members, next, err := s.idp.ListMembers(ctx, groupEmail, pageToken)
		if err != nil {
			return nil, fmt.Errorf("project %q group %q: %w", projectID, groupEmail, err)
		}

		for _, m := range members {
			if m.Type != models.MemberTypeUser {
				continue
			}
			norm := reconcileNormalizeEmail(m.Email)
			if norm == "" || seen[norm] {
				continue
			}
			seen[norm] = true
			result = append(result, reconcileCachedMember{
				normEmail: norm,
				rawEmail:  m.Email,
			})
		}

		if next == "" {
			break
		}
		pageToken = next
	}

	groupCache[normGroup] = result
	return result, nil
}

// checkCacheMissManaged runs priority-ordered HasMember checks across all
// configured entries in the location for a cache-miss user holding a managed
// pool. It stops on the first true membership hit.
func (s *ReconcileService) checkCacheMissManaged(
	ctx context.Context,
	license models.UserLicense,
	priorityEntries []reconcilePriorityEntry,
) (matchedTarget *reconcileTarget, invalidKey bool, err error) {
	checkedGroups := make(map[string]bool)

	for _, pe := range priorityEntries {
		for _, groupEmail := range pe.groups {
			normGroup := reconcileNormalizeEmail(groupEmail)
			if checkedGroups[normGroup] {
				continue
			}
			checkedGroups[normGroup] = true

			if err := ctx.Err(); err != nil {
				return nil, false, fmt.Errorf("context cancelled: %w", err)
			}

			isMember, err := s.idp.HasMember(ctx, groupEmail, license.UserEmail)
			if err != nil {
				if errors.Is(err, models.ErrInvalidMemberKey) {
					middleware.LoggerFromContext(ctx).WarnContext(ctx,
						"skipping licensed user with invalid member key",
						slog.String("problematic_username", license.UserEmail),
						slog.String("group_email", groupEmail),
					)
					return nil, true, nil
				}
				return nil, false, fmt.Errorf("checking membership: %w", err)
			}
			if isMember {
				return &reconcileTarget{
					key:         pe.key,
					sku:         pe.sku,
					configOrder: pe.configOrder,
					rawEmail:    license.UserEmail,
				}, false, nil
			}
		}
	}

	return nil, false, nil
}

// confirmDowngrade checks configured entries strictly above the cached target
// and up to and including the held tier in priority order via HasMember.
//   - Hit on held key -> cancels downgrade (cancelDowngrade = true).
//   - Hit on intermediate key -> retargets downgrade to that higher qualified tier.
//   - All false (or no entries in the check window) -> confirms cached target.
//   - ErrInvalidMemberKey -> skips user with WARN (invalidKey = true).
func (s *ReconcileService) confirmDowngrade(
	ctx context.Context,
	cand reconcileMoveCandidate,
	priorityEntries []reconcilePriorityEntry,
	directLaw bool,
) (finalTarget reconcileTarget, cancelDowngrade bool, invalidKey bool, err error) {
	checkedGroups := make(map[string]bool)

	for _, pe := range priorityEntries {
		if !reconcileInDowngradeCheckWindow(pe, cand.held, cand.target, directLaw) {
			continue
		}
		for _, groupEmail := range pe.groups {
			normGroup := reconcileNormalizeEmail(groupEmail)
			if checkedGroups[normGroup] {
				continue
			}
			checkedGroups[normGroup] = true

			if err := ctx.Err(); err != nil {
				return reconcileTarget{}, false, false, fmt.Errorf("context cancelled: %w", err)
			}

			isMember, err := s.idp.HasMember(ctx, groupEmail, cand.userEmail)
			if err != nil {
				if errors.Is(err, models.ErrInvalidMemberKey) {
					middleware.LoggerFromContext(ctx).WarnContext(ctx,
						"skipping licensed user with invalid member key",
						slog.String("problematic_username", cand.userEmail),
						slog.String("group_email", groupEmail),
					)
					return reconcileTarget{}, false, true, nil
				}
				return reconcileTarget{}, false, false, fmt.Errorf("checking membership: %w", err)
			}
			if isMember {
				if cand.held.managed && pe.key == cand.held.key {
					return reconcileTarget{}, true, false, nil
				}
				return reconcileTarget{
					key:         pe.key,
					sku:         pe.sku,
					configOrder: pe.configOrder,
					rawEmail:    cand.userEmail,
				}, false, false, nil
			}
		}
	}

	return cand.target, false, false, nil
}

// applyGrantsByKey groups grant/move items by target LicenseConfigKey, sorts
// keys and items deterministically, and flushes updates pool-by-pool in
// LicenseConfigIndex slice order with multi-pool exhaustion spill.
func (s *ReconcileService) applyGrantsByKey(
	ctx context.Context,
	projectID, projectNumber string,
	location models.Location,
	items []reconcileGrantItem,
	licenseIndex models.LicenseConfigIndex,
	dryRun, directLaw bool,
	grantedByTier map[models.SKU]int,
) (succeeded int, softFailed int, err error) {
	byKey := make(map[models.LicenseConfigKey][]reconcileGrantItem)
	for _, item := range items {
		if _, seen := byKey[item.target.key]; !seen {
			if err := reconcileRequirePool(projectID, location, item.target, licenseIndex, directLaw); err != nil {
				return 0, 0, err
			}
		}
		byKey[item.target.key] = append(byKey[item.target.key], item)
	}

	sortedKeys := slices.SortedFunc(maps.Keys(byKey), reconcileCompareKeys)

	for _, key := range sortedKeys {
		keyItems := byKey[key]
		slices.SortFunc(keyItems, func(a, b reconcileGrantItem) int {
			return cmp.Compare(a.normEmail, b.normEmail)
		})

		remaining := make([]models.LicenseUpdate, len(keyItems))
		for i, item := range keyItems {
			remaining[i] = models.LicenseUpdate{
				UserEmail: item.userEmail,
				SKU:       item.target.sku,
				Location:  location,
				Action:    models.LicenseActionGrant,
			}
		}

		for _, entry := range licenseIndex[key] {
			if len(remaining) == 0 {
				break
			}

			resolved := make([]models.LicenseUpdate, len(remaining))
			for i, u := range remaining {
				u.LicenseConfigPath = entry.Path
				resolved[i] = u
			}

			chunks := reconcileChunkUpdates(resolved, models.MaxBatchSize)
			var nextRemaining []models.LicenseUpdate

			for chunkIdx, chunk := range chunks {
				if err := ctx.Err(); err != nil {
					return succeeded, softFailed, fmt.Errorf("context cancelled: %w", err)
				}
				if dryRun {
					succeeded += len(chunk)
					grantedByTier[chunk[0].SKU] += len(chunk)
					continue
				}

				granted, chunkSoftFailed, err := s.grantBatch(ctx, projectID, projectNumber, entry, chunk)
				if err != nil {
					return succeeded, softFailed, err
				}
				succeeded += granted
				if granted > 0 {
					grantedByTier[chunk[0].SKU] += granted
				}
				if len(chunkSoftFailed) > 0 {
					// Pool is confirmed at zero free seats; carry unseated users
					// from this and all subsequent chunks straight to the next pool.
					nextRemaining = append(nextRemaining, chunkSoftFailed...)
					for _, remChunk := range chunks[chunkIdx+1:] {
						nextRemaining = append(nextRemaining, remChunk...)
					}
					break
				}
			}

			remaining = nextRemaining
		}

		softFailed += len(remaining)
	}

	return succeeded, softFailed, nil
}

// grantBatch issues a homogeneous BatchUpdateUserLicenses call for a single
// pool. On ErrLicensesExhausted, it fetches usage stats for observability and
// retries users 1-by-1 until hard exhaustion, returning unseated users so the
// caller can spill them to the key's next pool.
func (s *ReconcileService) grantBatch(
	ctx context.Context,
	projectID, projectNumber string,
	entry models.LicenseConfigEntry,
	batch []models.LicenseUpdate,
) (granted int, softFailedUpdates []models.LicenseUpdate, err error) {
	logger := middleware.LoggerFromContext(ctx)
	location := batch[0].Location

	if batchErr := s.geminiClient.BatchUpdateUserLicenses(ctx, projectID, location, batch); batchErr == nil {
		logger.DebugContext(ctx, "batch granted",
			slog.String("project_id", projectID),
			slog.Int("count", len(batch)),
			slog.String("license_config_path", entry.Path),
			slog.String("subscription_tier", string(batch[0].SKU)),
		)
		return len(batch), nil, nil
	} else if !errors.Is(batchErr, models.ErrLicensesExhausted) {
		return 0, nil, batchErr
	}

	usageStats, statsErr := s.geminiClient.FetchLicenseUsageStats(ctx, projectNumber, location)
	if statsErr != nil {
		return 0, nil, fmt.Errorf("fetching license usage stats after exhaustion: %w", statsErr)
	}

	used := usageStats[entry.Path]
	available := entry.AllocatedCount - used
	if available < 0 {
		available = 0
	}

	logger.WarnContext(ctx, "license pool nearing exhaustion, initiating 1-by-1 fallback",
		slog.String("project_id", projectID),
		slog.String("license_config_path", entry.Path),
		slog.Int64("reported_available", available),
		slog.Int("batch_size", len(batch)),
	)

	var successful int
	for _, u := range batch {
		if err := ctx.Err(); err != nil {
			return successful, nil, fmt.Errorf("context cancelled: %w", err)
		}
		if retryErr := s.geminiClient.BatchUpdateUserLicenses(ctx, projectID, location, []models.LicenseUpdate{u}); retryErr != nil {
			if errors.Is(retryErr, models.ErrLicensesExhausted) {
				logger.WarnContext(ctx, "1-by-1 fallback hit hard limit; pool is completely exhausted",
					slog.String("project_id", projectID),
					slog.Int("successful_so_far", successful),
					slog.String("license_config_path", entry.Path),
				)
				break
			}
			return successful, nil, retryErr
		}
		successful++
	}

	softFailedCount := len(batch) - successful

	if softFailedCount > 0 {
		logger.WarnContext(ctx, "1-by-1 fallback complete, soft-failing remaining users",
			slog.String("project_id", projectID),
			slog.String("license_config_path", entry.Path),
			slog.Int("soft_failed", softFailedCount),
		)
	}

	logger.DebugContext(ctx, "batch granted 1-by-1 after pool exhaustion",
		slog.String("project_id", projectID),
		slog.Int("successful_1_by_1_count", successful),
		slog.Int("soft_failed_count", softFailedCount),
		slog.String("license_config_path", entry.Path),
		slog.String("subscription_tier", string(batch[0].SKU)),
	)

	return successful, batch[successful:], nil
}

// --- pure private helpers (independent of joiner.go and gc.go) ---

func reconcileNormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func reconcileLastSeen(license models.UserLicense) time.Time {
	if !license.LastLoginTime.IsZero() {
		return license.LastLoginTime
	}
	return license.AssignmentTime
}

func reconcileIsStale(license models.UserLicense, thresholdDays int, now time.Time) bool {
	if thresholdDays <= 0 {
		return false
	}
	ref := reconcileLastSeen(license)
	return ref.IsZero() || ref.Before(now.AddDate(0, 0, -thresholdDays))
}

func reconcileParseLicenseConfigPath(path string) (models.Location, string, bool) {
	parts := strings.Split(path, "/")
	if len(parts) != 6 ||
		parts[0] != "projects" || parts[1] == "" ||
		parts[2] != "locations" || parts[3] == "" ||
		parts[4] != "licenseConfigs" || parts[5] == "" {
		return "", "", false
	}
	return models.Location(parts[3]), parts[5], true
}

func reconcileKeyForEntry(entry config.ProjectEntry, projectNumber string, directLaw bool) models.LicenseConfigKey {
	if directLaw {
		subID := ""
		if entry.SubscriptionID != nil {
			subID = *entry.SubscriptionID
		}
		return models.LicenseConfigKey{
			SubscriptionID: subID,
			ProjectNumber:  projectNumber,
			Location:       entry.Location,
		}
	}
	return models.LicenseConfigKey{
		SKU:           entry.SubscriptionTier,
		ProjectNumber: projectNumber,
		Location:      entry.Location,
	}
}

func reconcileRequirePool(
	projectID string,
	location models.Location,
	target reconcileTarget,
	licenseIndex models.LicenseConfigIndex,
	directLaw bool,
) error {
	entries, ok := licenseIndex[target.key]
	if ok && len(entries) > 0 {
		return nil
	}
	if directLaw {
		return fmt.Errorf("project %q: no licenseConfig found for SKU %q Subscription %q location %q", projectID, target.sku, target.key.SubscriptionID, location)
	}
	return fmt.Errorf("project %q: no licenseConfig found for SKU %q location %q", projectID, target.sku, location)
}

func reconcileBuildPoolLookup(
	projectNumber string,
	location models.Location,
	locEntries []config.ProjectEntry,
	licenseIndex models.LicenseConfigIndex,
	directLaw bool,
) map[reconcilePoolID]reconcilePoolMeta {
	configuredOrder := make(map[models.LicenseConfigKey]int, len(locEntries))
	for idx, entry := range locEntries {
		key := reconcileKeyForEntry(entry, projectNumber, directLaw)
		configuredOrder[key] = idx
	}

	lookup := make(map[reconcilePoolID]reconcilePoolMeta)
	for key, entries := range licenseIndex {
		if key.ProjectNumber != projectNumber || key.Location != location {
			continue
		}
		cfgOrder, isManaged := configuredOrder[key]
		if !isManaged {
			cfgOrder = -1
		}
		for _, entry := range entries {
			loc, cfgID, ok := reconcileParseLicenseConfigPath(entry.Path)
			if !ok {
				continue
			}
			sku := entry.SKU
			if sku == "" {
				sku = key.SKU
			}
			lookup[reconcilePoolID{location: loc, id: cfgID}] = reconcilePoolMeta{
				key:         key,
				sku:         sku,
				managed:     isManaged,
				configOrder: cfgOrder,
			}
		}
	}
	return lookup
}

func reconcileLookupPool(path string, poolLookup map[reconcilePoolID]reconcilePoolMeta) reconcilePoolMeta {
	loc, cfgID, ok := reconcileParseLicenseConfigPath(path)
	if !ok {
		return reconcilePoolMeta{configOrder: -1}
	}
	if meta, found := poolLookup[reconcilePoolID{location: loc, id: cfgID}]; found {
		return meta
	}
	return reconcilePoolMeta{configOrder: -1}
}

func reconcileBuildPriorityEntries(locEntries []config.ProjectEntry, projectNumber string, directLaw bool) []reconcilePriorityEntry {
	entries := make([]reconcilePriorityEntry, len(locEntries))
	if directLaw {
		// Reverse config order: last listed entry has highest priority.
		for i := range locEntries {
			origIdx := len(locEntries) - 1 - i
			e := locEntries[origIdx]
			entries[i] = reconcilePriorityEntry{
				key:         reconcileKeyForEntry(e, projectNumber, true),
				sku:         e.SubscriptionTier,
				configOrder: origIdx,
				groups:      e.Groups,
			}
		}
		return entries
	}

	for i, e := range locEntries {
		entries[i] = reconcilePriorityEntry{
			key:         reconcileKeyForEntry(e, projectNumber, false),
			sku:         e.SubscriptionTier,
			configOrder: i,
			groups:      e.Groups,
		}
	}
	// Descending SKU precedence (stable for entries sharing the same SKU).
	slices.SortStableFunc(entries, func(a, b reconcilePriorityEntry) int {
		return cmp.Compare(b.sku.Precedence(), a.sku.Precedence())
	})
	return entries
}

func reconcileIsDowngrade(held reconcilePoolMeta, target reconcileTarget, directLaw bool) bool {
	if directLaw && held.managed {
		return target.configOrder < held.configOrder
	}
	return held.sku.HasHigherPrecedenceThan(target.sku)
}

func reconcileInDowngradeCheckWindow(pe reconcilePriorityEntry, held reconcilePoolMeta, cachedTarget reconcileTarget, directLaw bool) bool {
	if directLaw {
		if held.managed {
			return pe.configOrder > cachedTarget.configOrder && pe.configOrder <= held.configOrder
		}
		return pe.configOrder > cachedTarget.configOrder && pe.sku.Precedence() <= held.sku.Precedence()
	}
	peRank := pe.sku.Precedence()
	return peRank > cachedTarget.sku.Precedence() && peRank <= held.sku.Precedence()
}

func reconcileCompareKeys(a, b models.LicenseConfigKey) int {
	if c := cmp.Compare(string(a.Location), string(b.Location)); c != 0 {
		return c
	}
	if c := cmp.Compare(a.ProjectNumber, b.ProjectNumber); c != 0 {
		return c
	}
	if c := cmp.Compare(string(a.SKU), string(b.SKU)); c != 0 {
		return c
	}
	return cmp.Compare(a.SubscriptionID, b.SubscriptionID)
}

func reconcileChunkUpdates(updates []models.LicenseUpdate, size int) [][]models.LicenseUpdate {
	if size <= 0 {
		size = models.MaxBatchSize
	}
	var chunks [][]models.LicenseUpdate
	for i := 0; i < len(updates); i += size {
		end := i + size
		if end > len(updates) {
			end = len(updates)
		}
		chunks = append(chunks, updates[i:end])
	}
	return chunks
}
