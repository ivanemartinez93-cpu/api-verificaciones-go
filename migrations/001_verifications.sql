CREATE TABLE IF NOT EXISTS verifications (
    id text PRIMARY KEY,
    source text NOT NULL,
    status text NOT NULL CHECK (status IN ('confirmed', 'failed')),
    sha256 text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
