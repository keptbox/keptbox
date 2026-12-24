import 'package:flutter/material.dart';

enum NoteCommand {
  bold, italic, strike, h1, h2, h3, bullet, number, check, quote,
  code, block, link, rule, indent, outdent,
}

bool markdownName(String name) => name.toLowerCase().endsWith('.md');
bool editableTextName(String name) => markdownName(name) || name.toLowerCase().endsWith('.txt');

final _list = RegExp(r'^([ \t]*)([-+*] \[[ xX]\] |[-+*] |\d{1,9}[.)] )');
final _heading = RegExp(r'^#{1,3} ');
final _quote = RegExp(r'^> ');
final _space = RegExp(r'^[ \t]*');
final _outdent = RegExp(r'^ {1,2}|^\t');
final _number = RegExp(r'^(\d+)([.)]) ');
final _check = RegExp(r'^[-+*] \[[ xX]\] $');
final _bullet = RegExp(r'^[-+*] $');
final _checked = RegExp(r'\[[xX]\]');

TextEditingValue _splice(String text, int start, int end, String insert, int from, [int? to]) =>
    TextEditingValue(text: text.replaceRange(start, end, insert), selection: TextSelection(baseOffset: start + from, extentOffset: start + (to ?? from)));

int _lineStart(String text, int start) => start == 0 ? 0 : text.lastIndexOf('\n', start - 1) + 1;

int _lineEnd(String text, int start) {
  final next = text.indexOf('\n', start);
  return next < 0 ? text.length : next;
}

TextEditingValue? continueNoteList(TextEditingValue value) {
  final text = value.text, start = value.selection.start, end = value.selection.end;
  if (!value.selection.isValid) return null;
  final first = _lineStart(text, start), last = _lineEnd(text, end);
  final prefix = _list.firstMatch(text.substring(first, start));
  if (prefix == null) return null;
  final rest = text.substring(first + prefix.end, start) + text.substring(end, last);
  if (rest.trim().isEmpty) return _splice(text, first, last, '', 0);
  final mark = prefix[2]!, number = _number.firstMatch(mark);
  final marker = number == null ? mark.replaceFirst(_checked, '[ ]') : '${int.parse(number[1]!) + 1}${number[2]} ';
  final insert = '\n${prefix[1]}$marker';
  return _splice(text, start, end, insert, insert.length);
}

TextEditingValue _wrap(String text, int start, int end, String mark) {
  final value = text.substring(start, end), width = mark.length;
  final isStar = mark == '*' || mark == '**';
  bool active(int count) => mark == '*' ? count.isOdd : count >= 2;
  int surroundingStars() {
    var count = 0;
    while (start > count && end + count < text.length && text[start - count - 1] == '*' && text[end + count] == '*') {
      count++;
    }
    return count;
  }

  if (start >= width && text.startsWith(mark, start - width) && text.startsWith(mark, end) &&
      (!isStar || active(surroundingStars()))) {
    return _splice(text, start - width, end + width, value, 0, value.length);
  }
  if (value.length >= 2 * width && value.startsWith(mark) && value.endsWith(mark)) {
    final open = RegExp(r'^\*+').stringMatch(value)?.length ?? 0;
    final close = RegExp(r'\*+$').stringMatch(value)?.length ?? 0;
    if (!isStar || active(open < close ? open : close)) {
      final inner = value.substring(width, value.length - width);
      return _splice(text, start, end, inner, 0, inner.length);
    }
  }
  return _splice(text, start, end, '$mark$value$mark', width, width + value.length);
}

TextEditingValue formatNote(TextEditingValue value, NoteCommand command) {
  final text = value.text;
  final start = value.selection.isValid ? value.selection.start : text.length;
  final end = value.selection.isValid ? value.selection.end : text.length;
  switch (command) {
    case NoteCommand.bold:
      return _wrap(text, start, end, '**');
    case NoteCommand.italic:
      return _wrap(text, start, end, '*');
    case NoteCommand.strike:
      return _wrap(text, start, end, '~~');
    case NoteCommand.code:
      return _wrap(text, start, end, '`');
    case NoteCommand.link:
      final label = text.substring(start, end).replaceAllMapped(RegExp(r'[\[\]\\]'), (m) => '\\${m[0]}');
      final insert = '[$label](https://)';
      return label.isEmpty ? _splice(text, start, end, insert, 1) : _splice(text, start, end, insert, label.length + 3, label.length + 11);
    default:
      break;
  }
  final first = _lineStart(text, start), last = _lineEnd(text, end > start ? end - 1 : start);
  final selected = text.substring(first, last);
  if (command == NoteCommand.block) {
    if (selected.startsWith('```\n') && selected.endsWith('\n```') && selected.length >= 8) {
      final inner = selected.substring(4, selected.length - 4);
      return _splice(text, first, last, inner, 0, inner.length);
    }
    if (first >= 4 && text.startsWith('```\n', first - 4) && text.startsWith('\n```', last)) {
      return _splice(text, first - 4, last + 4, selected, start - first, end - first);
    }
    return _splice(text, first, last, '```\n$selected\n```', start - first + 4, end - first + 4);
  }
  if (command == NoteCommand.rule) {
    final insert = selected.isEmpty ? '---\n\n' : '$selected\n\n---\n\n';
    return _splice(text, first, last, insert, insert.length);
  }

  final (pattern, mark) = switch (command) {
    NoteCommand.h1 => (_heading, '# '),
    NoteCommand.h2 => (_heading, '## '),
    NoteCommand.h3 => (_heading, '### '),
    NoteCommand.bullet => (_list, '- '),
    NoteCommand.number => (_list, '1. '),
    NoteCommand.check => (_list, '- [ ] '),
    NoteCommand.quote => (_quote, '> '),
    _ => (null, ''),
  };
  final lines = selected.split('\n');
  final matches = lines.map((line) => pattern?.firstMatch(line)).toList();
  final remove = pattern != null && matches.every((match) {
    if (match == null) return false;
    return switch (command) {
      NoteCommand.bullet => _bullet.hasMatch(match[2]!),
      NoteCommand.number => _number.hasMatch(match[2]!),
      NoteCommand.check => _check.hasMatch(match[2]!),
      _ => match[0] == mark,
    };
  });
  var oldOffset = first, newOffset = first, newStart = start, newEnd = end;
  final changed = StringBuffer();
  for (final (i, line) in lines.indexed) {
    final match = matches[i];
    final at = pattern == _list ? (match?[1] ?? _space.stringMatch(line)!).length : 0;
    var take = (match?.end ?? at) - at;
    var add = remove ? '' : command == NoteCommand.number ? '${i + 1}. ' : mark;
    if ((command == NoteCommand.indent || command == NoteCommand.outdent) && _list.hasMatch(line)) {
      if (command == NoteCommand.indent) {
        add = '  ';
      } else {
        take = _outdent.stringMatch(line)?.length ?? 0;
      }
    }
    int map(int position) {
      final offset = position - oldOffset;
      return newOffset + (offset < at ? offset : (offset - take).clamp(at, line.length) + add.length);
    }

    if (start >= oldOffset && start <= oldOffset + line.length) newStart = map(start);
    if (end >= oldOffset && end <= oldOffset + line.length) newEnd = map(end);
    final result = line.replaceRange(at, at + take, add);
    if (i > 0) changed.write('\n');
    changed.write(result);
    oldOffset += line.length + 1;
    newOffset += result.length + 1;
  }
  if (end == last + 1) newEnd = first + changed.length + 1;
  return _splice(text, first, last, changed.toString(), newStart - first, newEnd - first);
}

class NoteController extends TextEditingController {
  NoteController(String text) : super(text: text);

  final _undo = <TextEditingValue>[], _redo = <TextEditingValue>[];
  TextEditingValue? _compositionStart;
  bool get canUndo => _undo.isNotEmpty;
  bool get canRedo => _redo.isNotEmpty;

  void _remember(List<TextEditingValue> history, TextEditingValue value) {
    var space = 4 * 1024 * 1024 - value.text.length;
    var first = history.length;
    while (first > 0 && history.length - first < 99 && (space -= history[first - 1].text.length) >= 0) {
      first--;
    }
    history.removeRange(0, first);
    history.add(value.copyWith(composing: TextRange.empty));
  }

  @override
  set value(TextEditingValue next) {
    final previous = value;
    if (previous.isComposingRangeValid || next.isComposingRangeValid) {
      if (next.text != previous.text) _compositionStart ??= previous;
      if (next.isComposingRangeValid && !next.composing.isCollapsed) {
        super.value = next;
        return;
      }
      final anchor = _compositionStart;
      _compositionStart = null;
      if (anchor != null && anchor.text != next.text) {
        _remember(_undo, anchor);
        _redo.clear();
        super.value = next;
        return;
      }
    }
    if (previous.text != next.text) {
      final from = previous.selection.start, to = previous.selection.end;
      if (previous.selection.isValid && next.text.length == previous.text.length - (to - from) + 1 &&
          next.text[from] == '\n' && next.text.startsWith(previous.text.substring(0, from)) &&
          next.text.substring(from + 1) == previous.text.substring(to)) {
        next = continueNoteList(previous) ?? next;
      }
      if (previous.text != next.text) {
        _remember(_undo, previous);
        _redo.clear();
      }
    }
    super.value = next;
  }

  void format(NoteCommand command) => value = formatNote(value, command);

  void undo() {
    if (!canUndo) return;
    _remember(_redo, value);
    _compositionStart = null;
    super.value = _undo.removeLast();
  }

  void redo() {
    if (!canRedo) return;
    _remember(_undo, value);
    _compositionStart = null;
    super.value = _redo.removeLast();
  }
}

final _lineEnding = RegExp(r'\r\n?|\n');

// Keep the breaks on unchanged lines and on edits that keep the line count.
// Use the usual break where inserted or removed lines make the match unclear.
String preserveLineEndings(String original, String text) {
  if (!original.contains('\r')) return text;
  final endings = _lineEnding.allMatches(original).map((match) => match[0]!).toList();
  final counts = <String, int>{};
  for (final ending in endings) {
    counts.update(ending, (count) => count + 1, ifAbsent: () => 1);
  }
  final usual = counts.entries.reduce((a, b) => a.value >= b.value ? a : b).key;
  if (counts.length == 1) return text.replaceAll('\n', usual);

  final before = original.split(_lineEnding);
  final after = text.split('\n');
  final shorter = before.length < after.length ? before.length : after.length;
  var prefix = 0, suffix = 0;
  final shift = before.length - after.length;
  if (shift != 0) {
    while (prefix < shorter && before[prefix] == after[prefix]) {
      prefix++;
    }
    while (suffix < shorter - prefix &&
        before[before.length - 1 - suffix] == after[after.length - 1 - suffix]) {
      suffix++;
    }
  }
  final result = StringBuffer();
  for (var i = 0; i < after.length - 1; i++) {
    final source = shift == 0 || i < prefix ? i : i >= after.length - suffix ? i + shift : -1;
    result
      ..write(after[i])
      ..write(source >= 0 && source < endings.length ? endings[source] : usual);
  }
  return (result..write(after.last)).toString();
}
