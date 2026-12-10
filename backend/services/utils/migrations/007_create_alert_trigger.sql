-- +goose Up
CREATE TABLE market_mind.alert_trigger(
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES market_mind.users(id) ON DELETE CASCADE,
    alert_id BIGINT NOT NULL REFERENCES market_mind.alerts(id) ON DELETE CASCADE,
    market_id BIGINT NOT NULL REFERENCES market_mind.markets(id) ON DELETE CASCADE,
    triggered_at TIMESTAMPTZ NOT NULL DEFAULT statement_timestamp(),
);

-- +goose Down
DROP TABLE market_mind.alert_trigger;
