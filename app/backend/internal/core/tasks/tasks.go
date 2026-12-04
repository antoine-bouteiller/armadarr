// Package tasks runs the recurring jobs on one schedule and keeps the problems that jobs and other
// background sources report in one issue store.
package tasks

// TaskName is a task_name value: the name of a scheduled job.
type TaskName string

// IssueSource is an issue_source value: the job or component that reports an issue.
type IssueSource string

// IssueReason is an issue_reason value: why an issue exists.
type IssueReason string

// ReasonUnexpectedError marks a run that failed without a *Failure, which points at a bug.
const ReasonUnexpectedError IssueReason = "unexpected_error"

// runScope holds the failure of a job's last run. Only the manager writes it.
const runScope = "run"
