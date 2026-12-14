#!/bin/sh
# e.sh shot NAME | tap X Y | text T | key K | swipe x1 y1 x2 y2 [ms] | wait S
A=$HOME/Android/Sdk/platform-tools/adb
while [ $# -gt 0 ]; do case "$1" in
 shot) $A exec-out screencap -p > ${KEPT_WORK:-$HOME/.cache/keptbox}/$2.png; shift 2;;
 tap) $A shell input tap $2 $3; shift 3;;
 text) $A shell input text "$2"; shift 2;;
 key) $A shell input keyevent $2; shift 2;;
 swipe) ms=300; n=5
  case "${6:-x}" in *[!0-9]*) ;; *) ms=$6; n=6;; esac
  $A shell input swipe $2 $3 $4 $5 $ms; shift $n;;
 wait) sleep $2; shift 2;;
 *) echo "?? $1"; exit 1;;
esac; done
