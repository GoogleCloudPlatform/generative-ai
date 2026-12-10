package config

import (
	"fmt"
	"os"
	"strconv"

	"github.com/GoogleCloudPlatform/generative-ai/search/gemini-enterprise/group-licensing/internal/models"
)

// JobSettings holds the Cloud Run Job execution parameters read from
// well-known environment variables injected by the Cloud Run Jobs runtime.
type JobSettings struct {
	JobType            models.WorkflowType
	DryRun             bool
	DirectLaw          bool
	GCSkipGroupEval    bool
	GCGroupCachingMode bool
	TaskIndex          int
	TaskCount          int
}

// LoadJobSettings reads Cloud Run Job configuration from environment variables
// and returns a validated JobSettings. It returns a sentinel-wrapped error on
// every validation failure so callers can use errors.Is.
//
//   - JOB_TYPE (required): must be "joiner", "garbage_collection", or "reconcile".
//   - DRY_RUN (optional, default false): parsed via strconv.ParseBool.
//   - CLOUD_RUN_TASK_INDEX (optional, default 0): non-negative integer.
//   - CLOUD_RUN_TASK_COUNT (optional, default 1): integer >= 1.
//   - TaskIndex must be < TaskCount.
func LoadJobSettings() (*JobSettings, error) {
	// JOB_TYPE — required.
	rawJobType := os.Getenv("JOB_TYPE")
	jobType := models.WorkflowType(rawJobType)
	if jobType != models.WorkflowJoiner && jobType != models.WorkflowGarbageCollection && jobType != models.WorkflowReconcile {
		return nil, fmt.Errorf("JOB_TYPE %q is not a recognised workflow type: %w", rawJobType, models.ErrConfigInvalid)
	}

	// DRY_RUN — optional, default false.
	dryRun := false
	if raw := os.Getenv("DRY_RUN"); raw != "" {
		var err error
		dryRun, err = strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("DRY_RUN %q is not a valid boolean: %w", raw, models.ErrConfigInvalid)
		}
	}

	// DIRECT_LAW — optional, default false.
	directLaw := false
	if raw := os.Getenv("DIRECT_LAW"); raw != "" {
		var err error
		directLaw, err = strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("DIRECT_LAW %q is not a valid boolean: %w", raw, models.ErrConfigInvalid)
		}
	}

	// GC_SKIP_GROUP_EVAL — optional, default false.
	gcSkipGroupEval := false
	if raw := os.Getenv("GC_SKIP_GROUP_EVAL"); raw != "" {
		var err error
		gcSkipGroupEval, err = strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("GC_SKIP_GROUP_EVAL %q is not a valid boolean: %w", raw, models.ErrConfigInvalid)
		}
	}

	// GC_GROUP_CACHING_MODE — optional, default false.
	gcGroupCachingMode := false
	if raw := os.Getenv("GC_GROUP_CACHING_MODE"); raw != "" {
		var err error
		gcGroupCachingMode, err = strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("GC_GROUP_CACHING_MODE %q is not a valid boolean: %w", raw, models.ErrConfigInvalid)
		}
	}

	// CLOUD_RUN_TASK_INDEX — optional, default 0.
	taskIndex := 0
	if raw := os.Getenv("CLOUD_RUN_TASK_INDEX"); raw != "" {
		var err error
		taskIndex, err = strconv.Atoi(raw)
		if err != nil || taskIndex < 0 {
			return nil, fmt.Errorf("CLOUD_RUN_TASK_INDEX %q must be a non-negative integer: %w", raw, models.ErrConfigInvalid)
		}
	}

	// CLOUD_RUN_TASK_COUNT — optional, default 1.
	taskCount := 1
	if raw := os.Getenv("CLOUD_RUN_TASK_COUNT"); raw != "" {
		var err error
		taskCount, err = strconv.Atoi(raw)
		if err != nil || taskCount < 1 {
			return nil, fmt.Errorf("CLOUD_RUN_TASK_COUNT %q must be an integer >= 1: %w", raw, models.ErrConfigInvalid)
		}
	}

	// Cross-field: index must be a valid slot within the task pool.
	if taskIndex >= taskCount {
		return nil, fmt.Errorf("CLOUD_RUN_TASK_INDEX (%d) must be < CLOUD_RUN_TASK_COUNT (%d): %w", taskIndex, taskCount, models.ErrConfigInvalid)
	}

	return &JobSettings{
		JobType:            jobType,
		DryRun:             dryRun,
		DirectLaw:          directLaw,
		GCSkipGroupEval:    gcSkipGroupEval,
		GCGroupCachingMode: gcGroupCachingMode,
		TaskIndex:          taskIndex,
		TaskCount:          taskCount,
	}, nil
}
