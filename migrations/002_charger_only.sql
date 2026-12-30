-- 1: back up only while the device is on a charger (a device on battery tends to fall asleep over Wi-Fi).
ALTER TABLE devices ADD COLUMN charger_only INTEGER NOT NULL DEFAULT 0;
