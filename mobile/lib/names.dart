import 'dart:convert';

/// A name the server takes (its rules: docs/adr/0003-file-names.md, server/internal/names). What it would
/// refuse becomes what looks the same, as rclone does: a dot or a space at the end, the characters Windows
/// forbids, control characters. WhatsApp keeps documents and voice clips with no ending, "DOC-…-WA0008.",
/// and the server refused every one of them (K1703). Characters that look alike are kept apart from the
/// plain ones, so two names never become one; a name the server takes stays as it is.
String serverName(String name) {
  if (name.isEmpty) return '＿';
  final out = StringBuffer();
  for (final r in name.runes) {
    if (r < 0x20) {
      out.writeCharCode(0x2400 + r); // ␀ … ␟
    } else if (r == 0x7f) {
      out.writeCharCode(0x2421); // ␡
    } else if ((r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || r == 0x200b || r == 0xfeff) {
      out.writeCharCode(0xfffd); // a mark that turns or hides what follows: shown, never kept
    } else if (_wide[r] case final wide?) {
      out.writeCharCode(wide);
    } else {
      out.writeCharCode(r);
    }
  }
  var s = out.toString();
  var lead = 0;
  while (lead < s.length && s[lead] == ' ') {
    lead++;
  }
  if (lead > 0) s = '␠' * lead + s.substring(lead);
  var end = s.length;
  while (end > 0 && (s[end - 1] == ' ' || s[end - 1] == '.')) {
    end--;
  }
  if (end < s.length) s = s.substring(0, end) + s.substring(end).replaceAll('.', '．').replaceAll(' ', '␠');
  // Windows keeps these for itself, with any ending: "con.txt".
  final dot = s.indexOf('.');
  final base = dot < 0 ? s : s.substring(0, dot);
  if (_reserved.contains(base.trimRight().toUpperCase())) s = '$base＿${dot < 0 ? '' : s.substring(dot)}';
  if (utf8.encode(s).length > 255) {
    final i = s.lastIndexOf('.');
    final ending = i > 0 && s.length - i <= 16 ? s.substring(i) : '';
    final runes = s.substring(0, s.length - ending.length).runes.toList();
    final room = 255 - utf8.encode(ending).length;
    while (runes.isNotEmpty && utf8.encode(String.fromCharCodes(runes)).length > room) {
      runes.removeLast();
    }
    return serverName(String.fromCharCodes(runes) + ending); // cut, it may end in a dot or a space again
  }
  return s;
}

const _wide = {0x3c: 0xff1c, 0x3e: 0xff1e, 0x3a: 0xff1a, 0x22: 0xff02, 0x2f: 0xff0f, 0x5c: 0xff3c, 0x7c: 0xff5c, 0x3f: 0xff1f, 0x2a: 0xff0a};

const _reserved = {
  'CON', 'PRN', 'AUX', 'NUL', //
  'COM1', 'COM2', 'COM3', 'COM4', 'COM5', 'COM6', 'COM7', 'COM8', 'COM9',
  'LPT1', 'LPT2', 'LPT3', 'LPT4', 'LPT5', 'LPT6', 'LPT7', 'LPT8', 'LPT9',
  'COM¹', 'COM²', 'COM³', 'LPT¹', 'LPT²', 'LPT³', 'CONIN\$', 'CONOUT\$',
};
