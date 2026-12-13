// Package replay processes replay jobs in resumable chunks.
package replay

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
)

// ChunkSize is the number of tasks copied per transaction.
const ChunkSize = 1000

// ProcessChunk advances the oldest runnable replay job by one chunk in one transaction:
// INSERT ... SELECT up to chunk copies (replay_of set), advance tasks_created and the resume
// cursor, and mark the job completed when a short chunk shows nothing is left. Because the
// copies and the cursor commit together, a crash resumes exactly after the last chunk.
// It returns false when there was no job to work on.
func ProcessChunk(ctx context.Context, pool *pgxpool.Pool, chunk int) (worked bool, jobID uuid.UUID, err error) {
	err = store.InTx(ctx, pool, func(q *store.Queries, _ pgx.Tx) error {
		job, err := q.NextReplayJob(ctx)
		if err != nil {
			if store.IsNotFound(err) {
				return nil
			}
			return err
		}
		worked, jobID = true, job.ID
		if job.State == store.ReplayStateQueued {
			if err := q.StartReplayJob(ctx, job.ID); err != nil {
				return err
			}
		}
		res, err := q.ReplayChunk(ctx, store.ReplayChunkParams{TenantID: job.TenantID, EndpointID: job.EndpointID,
			Statuses: job.Statuses, Since: job.Since, Until: job.Until, JobCreatedAt: job.CreatedAt,
			AfterID: job.LastTaskID, Chunk: int32(chunk)})
		if err != nil {
			return err
		}
		var last *uuid.UUID
		if res.LastID != uuid.Nil {
			last = &res.LastID
		}
		if err := q.AdvanceReplayJob(ctx, store.AdvanceReplayJobParams{Inserted: res.Inserted, LastID: last, ID: job.ID}); err != nil {
			return err
		}
		if res.Inserted > 0 {
			if err := q.NotifyDeliveryReady(ctx); err != nil {
				return err
			}
		}
		if int(res.Inserted) < chunk {
			return q.FinishReplayJob(ctx, store.FinishReplayJobParams{State: store.ReplayStateCompleted, ID: job.ID})
		}
		return nil
	})
	return worked, jobID, err
}
