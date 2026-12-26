CREATE TABLE chunks(
    id INTEGER PRIMARY KEY,
    manifest_id INTEGER ,
    chunk_index INTEGER ,
    chunk_hash BLOB NOT NULL,
    chunk_size INTEGER,
    FOREIGN KEY (manifest_id) REFERENCES file_manifests(id)
)