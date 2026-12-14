#!/bin/bash
# Brings a render's sound up to where videos on the web are (-14 LUFS), without clipping: one gain for the whole
# of it, so the music's rises stay as they were cut, and a limiter for the few peaks above. The picture is kept.
#
#   promo/video/master.sh RENDER.mp4 OUT.mp4
set -euo pipefail
I=$(ffmpeg -nostats -i "$1" -af ebur128 -f null - 2>&1 | grep 'I:' | tail -1 | awk '{print $2}')
GAIN=$(awk "BEGIN { print -14 - ($I) }")
ffmpeg -v error -y -i "$1" -c:v copy -af "volume=${GAIN}dB,aresample=192000,alimiter=limit=0.84:attack=2:release=60:level=false,aresample=48000" -c:a aac -b:a 256k -movflags +faststart "$2"
echo "$2: was $I LUFS, $GAIN dB more"
