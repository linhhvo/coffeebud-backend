CREATE UNIQUE INDEX IF NOT EXISTS idx_activity_device_type_time
    ON activity_events (device_id, activity_type, timestamp);
