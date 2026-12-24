import 'dart:math';

import 'package:flutter/foundation.dart' show visibleForTesting;
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart' show NeedsWifi;

/// What the backup may send over mobile data in a calendar month, and what of it is used (K7207, ADR 0060).
/// Photos and folders share it. Without a [limit] it only counts.
///
/// A file that would go over is not started: half a file sent is data paid for and nothing backed up.
class MobileData {
  MobileData({this.limit, this.used = 0, this.keep});
  final int? limit;
  int used;

  /// Writes down what was sent, as it goes: a run that Android ends has used its data all the same.
  final Future<void> Function(int bytes)? keep;
  int _held = 0; // of the files on their way, still to be sent

  /// Nothing more fits, however small.
  bool get full => limit != null && used + _held >= limit!;

  /// Whether a file of this size would go now.
  bool fits(int size) => limit == null || used + _held + size <= limit!;

  /// Takes the room for [rest] bytes of a file, or null when they do not fit. Several files go at once, so the
  /// room is taken before the first byte.
  DataUse? begin(int rest, {int from = 0}) {
    if (!fits(rest)) return null;
    _held += rest;
    return DataUse._(this, rest, from);
  }
}

/// One file going over mobile data.
class DataUse {
  DataUse._(this._of, this._left, this._at);
  final MobileData _of;
  int _left, _at;

  /// How far the file is now.
  void at(int sent) {
    final went = sent - _at;
    _at = sent;
    if (went <= 0) return;
    final held = min(went, _left);
    _left -= held;
    _of
      .._held -= held
      ..used += went;
    _of.keep?.call(went);
  }

  /// It arrived, or stopped: the room it did not use is free again.
  void end() {
    _of._held -= _left;
    _left = 0;
  }
}

/// The network under one file of a backup, looked at before each of its parts (K7208): Wi-Fi can end in the
/// middle, and a long video then went on over mobile data, allowed or not. What goes over Wi-Fi is not counted.
class FileNetwork {
  FileNetwork(this._onWifi, {required this.onData, this.data});
  final Future<bool> Function() _onWifi;
  final bool onData; // may go over mobile data at all
  final MobileData? data;
  DataUse? _use;

  /// Before a part, at [at] of [total]. Throws [NeedsWifi] when it may not go now.
  Future<void> before(int at, int total) async {
    if (await _onWifi()) return end();
    if (!onData) throw const NeedsWifi('wifi');
    final data = this.data;
    if (data == null) return;
    if (_use != null && at >= _use!._at) return;
    end(); // the server has less than was sent: the rest is more than was taken
    _use = data.begin(total - at, from: at);
    if (_use == null) throw const NeedsWifi('data');
  }

  void sent(int at) => _use?.at(at);

  void end() {
    _use?.end();
    _use = null;
  }
}

const _limitKey = 'backup-data-limit', _usedKey = 'backup-data-used', _toldKey = 'backup-data-told';

/// The day it is; tests put their own here.
@visibleForTesting
DateTime Function() dataClock = DateTime.now;

String _month() {
  final now = dataClock();
  return '${now.year}-${now.month.toString().padLeft(2, '0')}';
}

// The month and its bytes in one value, so that neither is ever written without the other.
int _usedIn(SharedPreferences p) {
  final saved = (p.getString(_usedKey) ?? '').split(' ');
  return saved.length == 2 && saved[0] == _month() ? int.tryParse(saved[1]) ?? 0 : 0;
}

Future<SharedPreferences> get _prefs async {
  final p = await SharedPreferences.getInstance();
  await p.reload(); // the app and the background task are separate worlds
  return p;
}

Future<MobileData> loadMobileData() async {
  final p = await _prefs;
  return MobileData(limit: p.getInt(_limitKey), used: _usedIn(p), keep: _keep);
}

// One after another: two files that end together must both be counted.
Future<void> _writing = Future.value();
// What comes while one is being written goes together in the next, not in a queue of its own.
var _unkept = 0, _next = false;
Future<void> _keep(int bytes) {
  _unkept += bytes;
  if (_next) return _writing;
  _next = true;
  return _writing = _writing.then((_) async {
    _next = false;
    final all = _unkept;
    _unkept = 0;
    final p = await _prefs;
    await p.setString(_usedKey, '${_month()} ${_usedIn(p) + all}');
  }).catchError((_) {});
}

Future<void> saveDataLimit(int? bytes) async {
  final p = await _prefs;
  await (bytes == null ? p.remove(_limitKey) : p.setInt(_limitKey, bytes));
}

/// Whether to say now that the limit is reached: once a month for each limit, not at every new photo.
Future<bool> tellDataLimit() async {
  final p = await _prefs, now = '${_month()} ${p.getInt(_limitKey)}';
  if (p.getString(_toldKey) == now) return false;
  await p.setString(_toldKey, now);
  return true;
}
