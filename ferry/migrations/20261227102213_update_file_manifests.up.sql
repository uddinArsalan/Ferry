CREATE UNIQUE INDEX uq_file_path ON file_manifests(path);
CREATE UNIQUE INDEX uq_file_hash ON file_manifests(file_hash);
