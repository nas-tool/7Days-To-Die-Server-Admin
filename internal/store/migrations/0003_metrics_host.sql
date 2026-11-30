ALTER TABLE metric_samples ADD COLUMN host_cpu_percent REAL NOT NULL DEFAULT 0;
ALTER TABLE metric_samples ADD COLUMN host_mem_used INTEGER NOT NULL DEFAULT 0;
