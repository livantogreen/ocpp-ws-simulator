-- Table the simulator audits every OCPP exchange into
-- (see src/app/api/ocpp-audit-logs). Safe to run when it already exists.
--
--   psql "postgresql://ocpp:postgres@localhost:5433/csms" -f db/ocpp_audit_logs.sql
--
-- One row per exchange: the CALL [2] inserts it, the CALLRESULT [3] /
-- CALLERROR [4] updates message_type_id, response_status, response_payload
-- and updated_at. A CALL that never got a reply stays message_type_id = 2
-- with response_status Timeout / NoResponse (Offline for Heartbeat).

CREATE TABLE IF NOT EXISTS ocpp_audit_logs
(
    id                  bigserial PRIMARY KEY,
    station_id          varchar(64)  DEFAULT 'LGCHUPDC001' NOT NULL,
    ocpp_version        varchar(16)  NOT NULL
        CONSTRAINT ocpp_audit_logs_ocpp_version_check
            CHECK (ocpp_version IN ('1.6-J', '2.0.1', '2.1')),
    direction           varchar(16)  NOT NULL
        CONSTRAINT ocpp_audit_logs_direction_check
            CHECK (direction IN ('CS -> CSMS', 'CSMS -> CS')),
    message_type_id     smallint     NOT NULL
        CONSTRAINT ocpp_audit_logs_message_type_id_check
            CHECK (message_type_id IN (2, 3, 4)),
    message_id          varchar(64)  NOT NULL,
    action_name         varchar(64)  NOT NULL,
    sub_action_or_state varchar(64),
    response_status     varchar(64),
    evse_id             smallint,
    connector_id        smallint,
    request_payload     jsonb        DEFAULT '{}'::jsonb NOT NULL,
    response_payload    jsonb        DEFAULT '{}'::jsonb NOT NULL,
    created_at          timestamptz  DEFAULT now() NOT NULL,
    updated_at          timestamptz  DEFAULT now() NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_ocpp_logs_station_action
    ON ocpp_audit_logs (station_id ASC, action_name ASC, created_at DESC);

-- Lets the reply UPDATE find its row without scanning a station's history.
CREATE INDEX IF NOT EXISTS idx_ocpp_logs_station_message
    ON ocpp_audit_logs (station_id, message_id);
