-- Raw OpenF1 archive. Separate Postgres instance from the main normalized DB.
-- Append-only safekeeping of untouched API responses. Backend never reads this.

CREATE TYPE raw_source_t AS ENUM (
    'location',
    'car_data',
    'sessions',
    'drivers'
);

-- One row per OpenF1 API response (fetch window / batch).
-- payload holds the full JSON array exactly as returned by OpenF1.
CREATE TABLE raw_ingest (
    id bigserial PRIMARY KEY,
    source raw_source_t NOT NULL,
    session_key integer,
    window_start timestamptz,
    window_end timestamptz,
    fetched_at timestamptz NOT NULL DEFAULT now(),
    payload jsonb NOT NULL,

    CHECK (window_end IS NULL OR window_start IS NULL OR window_end >= window_start),

    -- Dedup by batch identity. NULLS NOT DISTINCT so null windows/session_key
    -- still collapse (Postgres 15+). Re-fetch upserts instead of duplicating.
    UNIQUE NULLS NOT DISTINCT (source, session_key, window_start, window_end)
);
