# Dolphin's plugins for the packages: built on the oldest system with KDE 6 they are for, for a plugin loads only where Qt
# is as new as the one it was built with (Debian 13: Qt 6.8). tools/dolphin.sh builds them for this machine alone.
FROM docker.io/library/debian:13
RUN apt-get update && apt-get install -y --no-install-recommends cmake extra-cmake-modules g++ make libkf6kio-dev libkf6service-dev libkf6purpose-dev qt6-base-dev && rm -rf /var/lib/apt/lists/*
