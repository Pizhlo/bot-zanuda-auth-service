package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"auth-service/internal/model"
)

// SaveDecision записывает вычисленное решение одной вставкой до отправки результата клиенту.
func (db *Repo) SaveDecision(ctx context.Context, d model.DecisionRecord) error {
	ctx, cancel := context.WithTimeout(ctx, db.insertTimeout)
	defer cancel()

	checks, err := json.Marshal(d.Checks)
	if err != nil {
		return fmt.Errorf("marshal decision checks: %w", err)
	}

	const insert = `INSERT INTO auth.decisions
 (decision_id, request_id, client_id, subject_id, checks, policy_version, authorization_model_id)
 VALUES ($1, $2, $3, $4, $5, $6, $7)`

	_, err = db.db.ExecContext(ctx, insert, d.DecisionID, d.RequestID, d.ClientID, d.SubjectID, string(checks), d.PolicyVersion, d.AuthorizationModelID)
	if err != nil {
		return fmt.Errorf("insert decision: %w", err)
	}

	return nil
}
