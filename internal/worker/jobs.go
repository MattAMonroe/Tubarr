package worker

import (
	"context"

	"github.com/psyonixmonroe/tubarr/internal/db"
	"github.com/psyonixmonroe/tubarr/internal/model"
)

// Job record helpers. They use Background contexts on purpose: job
// bookkeeping must survive cancellation of the tick or request that
// triggered it.

func (w *Worker) createJob(kind, refID string) model.DownloadJob {
	job := model.DownloadJob{
		ID:        db.NewID(),
		Kind:      kind,
		RefID:     refID,
		Status:    model.JobRunning,
		StartedAt: nowUTC(),
	}
	_, err := w.db.ExecContext(context.Background(),
		`INSERT INTO download_jobs (id, kind, ref_id, status, started_at)
		 VALUES (?, ?, ?, ?, ?)`,
		job.ID, job.Kind, job.RefID, job.Status, job.StartedAt)
	if err != nil {
		w.log.Error("create job", "kind", kind, "err", err)
	}
	return job
}

func (w *Worker) logJob(jobID, level, message string) {
	if _, err := w.db.ExecContext(context.Background(),
		`INSERT INTO job_log (id, job_id, level, message, ts)
		 VALUES (?, ?, ?, ?, ?)`,
		db.NewID(), jobID, level, message, nowUTC()); err != nil {
		w.log.Error("job log", "job", jobID, "err", err)
	}
}

func (w *Worker) doneJob(jobID, message string) {
	w.logJob(jobID, "info", message)
	if _, err := w.db.ExecContext(context.Background(),
		`UPDATE download_jobs SET status = ?, progress = 100, detail = ?,
		 finished_at = ? WHERE id = ?`,
		model.JobDone, message, nowUTC(), jobID); err != nil {
		w.log.Error("done job", "job", jobID, "err", err)
	}
}

func (w *Worker) failJob(jobID, message string) {
	w.logJob(jobID, "error", message)
	if _, err := w.db.ExecContext(context.Background(),
		`UPDATE download_jobs SET status = ?, error = ?, detail = ?,
		 finished_at = ? WHERE id = ?`,
		model.JobFailed, message, message, nowUTC(), jobID); err != nil {
		w.log.Error("fail job", "job", jobID, "err", err)
	}
}

// setJobProgress records where a running job is. Called sparingly: the
// sync loops throttle to every few percent so this stays cheap.
func (w *Worker) setJobProgress(jobID string, progress int, detail string) {
	if _, err := w.db.ExecContext(context.Background(),
		`UPDATE download_jobs SET progress = ?, detail = ?
		 WHERE id = ? AND status = ?`,
		progress, detail, jobID, model.JobRunning); err != nil {
		w.log.Error("job progress", "job", jobID, "err", err)
	}
}
