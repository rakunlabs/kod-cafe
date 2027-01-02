-- What the owner calls a room here. kod doesn't know it, and never sends one.
ALTER TABLE rooms ADD COLUMN name TEXT NOT NULL DEFAULT '';
