# What lists the packages for apt and for dnf and zypper (tools/package-repo.sh). It never sees the key.
FROM docker.io/library/debian:13
RUN export DEBIAN_FRONTEND=noninteractive && apt-get update && apt-get install -y --no-install-recommends apt-utils createrepo-c rpm-common && rm -rf /var/lib/apt/lists/*
