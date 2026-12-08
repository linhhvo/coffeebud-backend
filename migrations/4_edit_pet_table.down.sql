ALTER TABLE pet_states
    ADD COLUMN avatar_id varchar(50) DEFAULT 'default_avatar';

ALTER TABLE pet_states
    DROP COLUMN device_id,
    DROP COLUMN happy_avatar_url,
    DROP COLUMN neutral_avatar_url,
    DROP COLUMN sad_avatar_url;

ALTER TABLE activity_events
    ADD CONSTRAINT device_id FOREIGN KEY (device_id) REFERENCES devices (device_id);
