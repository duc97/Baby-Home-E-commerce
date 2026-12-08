# archive_command runs inside the Postgres server process, so pgBackRest must live in this image.
FROM postgres:17

RUN apt-get update \
    && apt-get install -y --no-install-recommends pgbackrest \
    && rm -rf /var/lib/apt/lists/*

# PGDATA is a subdirectory of this mount so the mount itself can be a ZFS dataset root.
# Pre-owned by postgres so fresh named volumes inherit the ownership.
RUN mkdir -p /var/lib/postgresql/cluster && chown postgres:postgres /var/lib/postgresql/cluster

# Repository 2 (B9.2): a fresh named volume inherits this ownership, so pgBackRest (running as postgres) can write to it.
RUN mkdir -p /var/lib/pgbackrest-repo2 && chown postgres:postgres /var/lib/pgbackrest-repo2
