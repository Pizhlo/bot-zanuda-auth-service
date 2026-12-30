CREATE TABLE auth.decisions (
    decision_id UUID PRIMARY KEY,
    request_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    client_id TEXT NOT NULL,
    subject_id UUID NOT NULL,
    checks JSONB NOT NULL CHECK (
        jsonb_typeof(checks) = 'array' AND jsonb_array_length(checks) BETWEEN 1 AND 100
    ),
    policy_version TEXT NOT NULL,
    authorization_model_id TEXT NOT NULL
);

CREATE INDEX decisions_request_id_idx ON auth.decisions (request_id);
