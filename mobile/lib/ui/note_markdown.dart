import 'dart:async';
import 'dart:collection';
import 'dart:convert';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../share_in.dart' show platform;
import '../screens/shell.dart' show Notice, guard, say;
import 'theme.dart';
import 'widgets.dart' show thumbnailOf;

// Markdown as people write it in their notes, Obsidian's additions with it (ADR 0078): read into blocks that are drawn as
// text. web/src/lib/note-markdown.ts reads the same way, and has the same tests.
enum InlineKind { text, code, tag, foot, bold, italic, strike, mark, link, file }

class Inline {
  const Inline(this.kind, {this.text = '', this.address, this.name = '', this.embed = false, this.width, this.children = const []});
  final InlineKind kind;
  final String text;
  final String? address;

  /// Another file by its name: a link to it, or its picture in the note ([embed]).
  final String name;
  final bool embed;
  final double? width;
  final List<Inline> children;
}

enum BlockKind { paragraph, h1, h2, h3, h4, h5, h6, code, rule, list, quote, callout, table, properties, footnote }

class Block {
  Block(this.kind, {this.parts = const [], this.text = '', this.type = '', this.ordered = false, this.open, this.blocks = const [], this.align = const [], this.rows = const [], this.values = const []});
  final BlockKind kind;
  final List<Inline> parts; // of a callout: its title
  final String text; // of code; of a footnote: its sign
  final String type; // of code: the language; of a callout: which
  final bool ordered;
  final bool? open; // a callout that folds
  final List<Block> blocks;
  final List<TextAlign> align;
  final List<List<List<Inline>>> rows; // of a table, the first its head
  final List<(String, String)> values;
  final items = <Item>[];
}

class Item {
  Item(this.parts, this.number, this.checked);
  final List<Inline> parts;
  final String? number;
  final bool? checked;
  final children = <Block>[];
}

final _addressStart = RegExp(r'^https?://[^/?#]', caseSensitive: false);
final _unsafe = RegExp(r'[\s\\\u0000-\u001f\u007f-\u009f\u200e\u200f\u202a-\u202e\u2066-\u2069]');
final _escape = RegExp(r'\\([\\`*_~\[\]!|#=])');
// A note can come from anyone. So every pattern here can match a line in one way only: the
// time to read a note grows with its length and no faster.
final _inlineMatch = RegExp([
  r'\\[\\`*_~\[\]!|#=]', // 1, 2, 3: [[file|words]]
  r'(!?)\[\[([^\[\]|\n]{1,300})(?:\\?\|([^\[\]\n]{0,300}))?\]\]', // 4: a footnote
  r'\[\^([^\]\s]{1,40})\]', // 5, 6: [words](address)
  r'!?\[((?:\\[^\n]|[^\[\]\\\n])*)\]\(([^()\s]+)\)', // 7, 8: code
  r'(`)([^`\n]+)`', // 9: bold and the like begins; [_Endings] finds where it ends
  r'(\*{1,3}|_{1,3}|~~|==)(?=\S)', // 10: an address as it is
  r'''(https?:\/\/[^\s<>"'`|\\]{1,2000})''', // 11: a tag
  r'#([\p{L}\p{N}_\/\-]{1,80})',
].join('|'), unicode: true);
final _word = RegExp(r'[\p{L}\p{N}]', unicode: true);
final _heading = RegExp(r'^(#{1,6}) +(.*)$', dotAll: true);
final _fence = RegExp(r'^ {0,3}(`{3,}|~{3,})(?![^`]*`)[ \t]*([^\s`~]*)');
final _rule = RegExp(r'^ {0,3}(?:(?:-[ \t]*){3,}|(?:\*[ \t]*){3,}|(?:_[ \t]*){3,})$');
final _item = RegExp(r'^([ \t]*)(?:[-+*] |(\d{1,9})[.)] )(?:\[([ xX])\] )?(.*)$', dotAll: true);
final _quoted = RegExp(r'^ {0,3}>');
final _callout = RegExp(r'^\[!([\p{L}\p{N}_\-]{1,40})\]([+\-]?)[ \t]*(.*)$', unicode: true, dotAll: true);
final _note = RegExp(r'^\[\^([^\]\s]{1,40})\]:[ \t]*(.*)$', dotAll: true);
final _property = RegExp(r'^([\p{L}\p{N}_ .\-]{1,60}):(?:[ \t]+(.*))?$', unicode: true, dotAll: true);
final _goesOn = RegExp(r'^(?:  |\t)\s*\S');

String? _address(String raw) {
  if (!_addressStart.hasMatch(raw) || _unsafe.hasMatch(raw)) return null;
  final url = Uri.tryParse(raw);
  if (url == null || url.host.isEmpty || url.authority.contains('@') || url.port > 65535) return null;
  return url.toString();
}

// A file beside the note, from a link without an address of its own: its name alone, whatever folders are written before it.
String? _fileName(String raw) {
  if (RegExp(r'^[a-z][a-z0-9+.\-]*:', caseSensitive: false).hasMatch(raw) || raw.startsWith('#') || raw.startsWith('//')) return null;
  var name = raw.split(RegExp('[#?]')).first;
  try {
    name = Uri.decodeComponent(name);
  } on Object {
    // As it is written.
  }
  name = name.substring(name.lastIndexOf('/') + 1).trim();
  return name.isEmpty || name == '.' || name == '..' || name.contains(RegExp(r'[\\\u0000-\u001f]')) ? null : name;
}

String _unescape(String text) => text.replaceAllMapped(_escape, (match) => match[1]!);

/// Where the first mark from a place on stands that can end words, one after a letter that is no space. What was found is
/// kept, so that a text full of marks is gone through once and not once for each of them.
class _Endings {
  _Endings(this.text);
  final String text;
  final _found = <String, (int, int)>{};
  static final _space = RegExp(r'\s');

  /// The place of the first [mark] from [first] on, null when there is none.
  int? of(String mark, int first) {
    if (_found[mark] case (final from, final at) when first >= from && first <= at) return at > text.length ? null : at;
    var at = first > text.length ? -1 : text.indexOf(mark, first);
    while (at >= 0 && _space.hasMatch(text[at - 1])) {
      at = text.indexOf(mark, at + 1);
    }
    _found[mark] = (first, at < 0 ? text.length + 1 : at);
    return at < 0 ? null : at;
  }
}

List<Inline> _inline(String text, [int depth = 0]) {
  if (depth >= 8) return [Inline(InlineKind.text, text: text)];
  final parts = <Inline>[], said = StringBuffer(), endings = _Endings(text);
  void say(String words) => said.write(words);
  void add(Inline part) {
    if (said.isNotEmpty) parts.add(Inline(InlineKind.text, text: said.toString()));
    said.clear();
    parts.add(part);
  }

  bool isWord(String s) => s.isNotEmpty && _word.hasMatch(s);
  // What is said so far goes to [from]; the next is looked for at [next], further on after a mark that begins nothing.
  var from = 0, next = 0;
  while (true) {
    final match = _inlineMatch.allMatches(text, next).firstOrNull;
    if (match == null) break;
    final start = match.start, begins = match[9], bare = match[10], tag = match[11];
    var whole = match[0]!, end = match.end, inside = '';
    var mark = begins;
    if (begins != null) {
      // *** may be three marks, two or one: the longest that ends within 2048 letters.
      for (mark = begins; mark!.isNotEmpty; mark = begins.startsWith(RegExp('[~=]')) ? '' : mark.substring(1)) {
        final first = start + mark.length, at = endings.of(mark, first + 1);
        if (at == null || at - first > 2048) continue;
        inside = text.substring(first, at);
        end = at + mark.length;
        whole = text.substring(start, end);
        break;
      }
      if (mark.isEmpty) {
        next = start + 1; // a letter like any other
        continue;
      }
    }
    final before = start == 0 ? '' : text[start - 1], after = end == text.length ? '' : text[end];
    // Inside a word an underscore is a letter, and a # or an address is no beginning.
    if (mark != null && mark.startsWith('_') && (isWord(before) || isWord(after)) ||
        (tag != null || bare != null) && (isWord(before) || const ['/', '&', '#'].contains(before)) ||
        tag != null && !tag.contains(RegExp(r'[^\p{N}]', unicode: true))) {
      final skip = mark ?? whole[0];
      say(text.substring(from, start) + skip);
      from = next = start + skip.length;
      continue;
    }
    say(text.substring(from, start));
    from = next = end;
    if (match[2] case final target?) {
      final embeds = match[1]!.isNotEmpty, alias = match[3]?.trim() ?? '';
      final name = _fileName(target.replaceFirst(RegExp(r'\\$'), '')), size = embeds ? RegExp(r'^(\d{1,4})(?:x\d{1,4})?$').firstMatch(alias) : null;
      if (name != null) {
        add(Inline(InlineKind.file, name: name, text: size == null && alias.isNotEmpty ? alias : target.trim(), embed: embeds, width: size == null ? null : double.parse(size[1]!)));
      } else {
        say(alias.isNotEmpty ? alias : target.replaceFirst(RegExp('^#'), ''));
      }
    } else if (match[4] case final foot?) {
      add(Inline(InlineKind.foot, text: foot));
    } else if (match[5] case final label?) {
      final raw = match[6]!, address = _address(raw), name = address == null ? _fileName(raw) : null, words = _unescape(label);
      // A picture from elsewhere is not fetched: that would tell the other server who reads this note, and when.
      if (address != null) {
        add(Inline(InlineKind.link, text: words.isEmpty ? address : words, address: address));
      } else if (name != null) {
        add(Inline(InlineKind.file, name: name, text: words.isEmpty ? name : words, embed: whole.startsWith('!')));
      } else {
        say(raw.startsWith('#') ? words : whole);
      }
    } else if (match[7] != null) {
      add(Inline(InlineKind.code, text: match[8]!));
    } else if (mark != null) {
      final kind = mark == '~~' ? InlineKind.strike : mark == '==' ? InlineKind.mark : mark.length == 1 ? InlineKind.italic : InlineKind.bold;
      final children = _inline(inside, depth + 1);
      add(Inline(kind, children: mark.length == 3 ? [Inline(InlineKind.italic, children: children)] : children));
    } else if (bare != null) {
      var length = bare.length;
      while (length > 0 && '.,;:!?)]*_~'.contains(bare[length - 1])) {
        length--;
      }
      final clean = bare.substring(0, length), address = _address(clean);
      if (address != null) {
        add(Inline(InlineKind.link, text: clean, address: address));
      } else {
        say(clean);
      }
      from = next = start + clean.length;
    } else if (tag != null) {
      add(Inline(InlineKind.tag, text: tag));
    } else {
      say(_unescape(whole));
    }
  }
  say(text.substring(from));
  if (said.isNotEmpty) parts.add(Inline(InlineKind.text, text: said.toString()));
  return parts;
}

/// The cells of a line of a table; a | in code or after a \ is a letter.
List<String> _cells(String line) {
  final out = <String>[], cell = StringBuffer();
  var code = false;
  line = line.trim();
  void end() {
    out.add(cell.toString().trim());
    cell.clear();
  }

  final lastTick = line.lastIndexOf('`');
  for (var i = line.startsWith('|') ? 1 : 0; i < line.length; i++) {
    final c = line[i];
    if (c == r'\' && i + 1 < line.length && line[i + 1] == '|') {
      cell.write('|');
      i++;
    } else if (c == '|' && !code) {
      end();
    } else {
      if (c == '`') code = !code && lastTick > i;
      cell.write(c);
    }
  }
  if (cell.toString().trim().isNotEmpty || !line.endsWith('|')) end();
  return out;
}

List<TextAlign>? _columns(String? line) {
  if (line == null || !RegExp(r'^[ \t|:\-]+$').hasMatch(line) || !line.contains('-') || !line.contains('|')) return null;
  final all = _cells(line);
  if (all.length > 60 || !all.every(RegExp(r'^:?-+:?$').hasMatch)) return null;
  return [for (final c in all) c.endsWith(':') ? (c.startsWith(':') ? TextAlign.center : TextAlign.end) : TextAlign.start];
}

String _bare(String value) => value.replaceFirstMapped(RegExp(r'''^(["'])(.*)\1$'''), (m) => m[2]!);

/// What a note says about itself at its top, between two lines of ---.
(List<(String, String)>, int)? _properties(List<String> lines) {
  if (lines.first.trimRight() != '---') return null;
  final values = <(String, String)>[];
  for (var i = 1; i < lines.length && i < 200; i++) {
    final line = lines[i].trimRight();
    if (line == '---') return values.isEmpty ? null : (values, i + 1);
    final own = _property.firstMatch(line), more = RegExp(r'^\s*-\s+(.*)$', dotAll: true).firstMatch(line);
    if (own != null) {
      values.add((own[1]!.trim(), _bare((own[2] ?? '').replaceFirstMapped(RegExp(r'^\[(.*)\]$'), (m) => m[1]!))));
    } else if (more != null && values.isNotEmpty) {
      final (name, value) = values.last;
      values.last = (name, '$value${value.isEmpty ? '' : ', '}${_bare(more[1]!)}');
    } else if (line.isNotEmpty) {
      return null;
    }
  }
  return null;
}

List<Block> readMarkdown(String text) {
  final lines = text.split(RegExp(r'\r\n?|\n'));
  final room = _Room();
  if (_properties(lines) case (final values, final next)) return [Block(BlockKind.properties, values: values), ..._read(lines.sublist(next), 0, room)];
  return _read(lines, 0, room);
}

/// What there is still room for. [empty]: cells that a table's rows leave out and that are added in a note, as two letters could
/// else ask for sixty. [widgets]: links and the like made within one run of words.
class _Room {
  int empty = 10000, widgets = 3 * _mostWithin;
}

List<Block> _read(List<String> lines, int depth, _Room room) {
  final blocks = <Block>[], paragraph = <String>[];
  final stack = <(int, Block)>[];
  void flush() {
    if (paragraph.isEmpty) return;
    blocks.add(Block(BlockKind.paragraph, parts: _inline(paragraph.join('\n'))));
    paragraph.clear();
  }

  for (var i = 0; i < lines.length; i++) {
    final line = lines[i], opening = _fence.firstMatch(line), heading = _heading.firstMatch(line);
    final item = _item.firstMatch(line), rule = _rule.hasMatch(line);
    if (item != null && !rule) {
      flush();
      var deep = item[1]!.replaceAll('\t', '  ').length;
      if (stack.length >= 12 && deep > stack.last.$1) deep = stack.last.$1;
      final ordered = item[2] != null;
      while (stack.isNotEmpty && stack.last.$1 > deep) {
        stack.removeLast();
      }
      final current = stack.lastOrNull;
      if (current == null || current.$1 != deep || current.$2.ordered != ordered) {
        final block = Block(BlockKind.list, ordered: ordered);
        if (current?.$1 == deep) stack.removeLast();
        final parent = stack.lastOrNull?.$2.items.lastOrNull;
        (parent?.children ?? blocks).add(block);
        stack.add((deep, block));
      }
      stack.last.$2.items.add(Item(_inline(item[4]!), item[2], item[3] == null ? null : item[3] != ' '));
      continue;
    }
    // The words of an item go on under it, set in.
    if (stack.isNotEmpty && opening == null && _goesOn.hasMatch(line)) {
      stack.last.$2.items.last.parts.addAll([const Inline(InlineKind.text, text: '\n'), ..._inline(line.trim())]);
      continue;
    }
    stack.clear();
    final foot = _note.firstMatch(line), quoted = _quoted.hasMatch(line);
    final align = line.contains('|') && !quoted ? _columns(i + 1 < lines.length ? lines[i + 1] : null) : null, head = align == null ? null : _cells(line);
    if (opening != null) {
      flush();
      final marker = opening[1]!, code = <String>[];
      for (i++; i < lines.length; i++) {
        final close = lines[i].trim();
        if (close.length >= marker.length && close.codeUnits.every((c) => c == marker.codeUnitAt(0))) break;
        code.add(lines[i]);
      }
      final language = opening[2]!;
      blocks.add(Block(BlockKind.code, text: code.join('\n'), type: language.length > 30 ? language.substring(0, 30) : language));
    } else if (heading != null) {
      flush();
      blocks.add(Block(BlockKind.values[BlockKind.h1.index + heading[1]!.length - 1], parts: _inline(heading[2]!.trimRight())));
    } else if (rule) {
      flush();
      blocks.add(Block(BlockKind.rule));
    } else if (quoted && depth < 6) {
      flush();
      final within = <String>[];
      for (; i < lines.length && _quoted.hasMatch(lines[i]); i++) {
        within.add(lines[i].replaceFirst(RegExp(r'^ {0,3}> ?'), ''));
      }
      i--;
      final box = _callout.firstMatch(within.first);
      if (box != null) {
        final type = box[1]!, title = box[3]!.trim(), folds = box[2]!;
        blocks.add(Block(BlockKind.callout, type: type.toLowerCase(), parts: _inline(title.isNotEmpty ? title : type[0].toUpperCase() + type.substring(1).toLowerCase()),
            open: folds.isEmpty ? null : folds == '+', blocks: _read(within.sublist(1), depth + 1, room)));
      } else {
        blocks.add(Block(BlockKind.quote, blocks: _read(within, depth + 1, room)));
      }
    } else if (align != null && head!.length == align.length) {
      flush();
      List<List<Inline>> row(List<String> words) {
        final own = [for (final w in words.take(align.length)) _inline(w)];
        while (own.length < align.length && room.empty-- > 0) {
          own.add(const []);
        }
        return own;
      }

      final rows = [row(head)];
      for (i += 2; i < lines.length && lines[i].contains('|'); i++) {
        rows.add(row(_cells(lines[i])));
      }
      i--;
      blocks.add(Block(BlockKind.table, align: align, rows: rows));
    } else if (foot != null) {
      flush();
      blocks.add(Block(BlockKind.footnote, text: foot[1]!, parts: _inline(foot[2]!)));
    } else if (line.trim().isEmpty) {
      flush();
    } else {
      paragraph.add(line);
    }
  }
  flush();
  return blocks;
}

enum CodeKind { plain, comment, string, number, word }

final _hashComments = RegExp(r'^(py|python|sh|bash|zsh|shell|console|ya?ml|toml|rb|ruby|dockerfile|make|makefile|ini|conf|r|perl|nix)$');
final _dashComments = RegExp(r'^(sql|lua|hs|haskell|elm)$');
const _words = 'abstract|and|as|async|await|break|case|catch|class|const|continue|def|default|defer|del|do|elif|else|enum|except|export|extends|false|final|finally|fn|for|from|func|function|go|if|implements|import|in|interface|is|lambda|let|match|mut|new|nil|none|not|null|or|package|pass|private|protected|pub|public|raise|return|select|self|static|struct|super|switch|this|throw|true|try|type|use|val|var|void|where|while|with|yield|insert|update|delete|create|table|join|echo|then|fi|done';

/// Code with its comments, strings, numbers and usual words told apart: the same few rules for every language.
List<(CodeKind, String)> coloredCode(String text, String language) {
  final name = language.toLowerCase();
  if (name.isEmpty || RegExp(r'^(text|txt|plain|md|markdown|mermaid)$').hasMatch(name) || text.length > 20000) return [(CodeKind.plain, text)];
  final comment = _hashComments.hasMatch(name) ? r'#[^\n]*' : _dashComments.hasMatch(name) ? r'--[^\n]*' : r'//[^\n]*|/\*[\s\S]{0,4000}?\*/';
  final find = RegExp('($comment)' r'''|("(?:\\.|[^"\\\n]){0,1000}"|'(?:\\.|[^'\\\n]){0,1000}')|(\b\d[\w.]*)|\b(''' '$_words)' r'\b', caseSensitive: !_dashComments.hasMatch(name));
  final out = <(CodeKind, String)>[];
  var from = 0;
  for (final m in find.allMatches(text)) {
    if (m.start > from) out.add((CodeKind.plain, text.substring(from, m.start)));
    out.add((m[1] != null ? CodeKind.comment : m[2] != null ? CodeKind.string : m[3] != null ? CodeKind.number : CodeKind.word, m[0]!));
    from = m.end;
  }
  if (from < text.length) out.add((CodeKind.plain, text.substring(from)));
  return out;
}

/// The other files a note names (`[[Plan]]`, `![[map.png]]`): found by name among all of one's own, those beside the note
/// first, as people write them without saying where they are. Each name is looked for once.
class NoteFiles {
  NoteFiles(this.api, this.note, this.show);
  final Api api;
  final Node note;
  final void Function(BuildContext, Node) show;
  final _found = <String, Future<Node?>>{};

  // Pictures are looked for as the note is read, without anyone asking: each is a search on the server, and a note of 200 KB can
  // name twenty thousand. So only this many, a few at a time.
  static const _pictures = 200, _atOnce = 4;
  final _named = <String>{}, _waiting = Queue<Completer<void>>();
  var _running = 0;
  static final _none = Future<Node?>.value();

  Future<Node?> picture(String name) {
    if (!_named.contains(name) && _named.length >= _pictures) return _none;
    _named.add(name);
    return find(name, _inTurn);
  }

  Future<T> _inTurn<T>(Future<T> Function() ask) async {
    if (_running < _atOnce) {
      _running++;
    } else {
      final turn = Completer<void>();
      _waiting.add(turn);
      await turn.future; // the place of the one before is handed on
    }
    try {
      return await ask();
    } finally {
      _waiting.isEmpty ? _running-- : _waiting.removeFirst().complete();
    }
  }

  Future<Node?> find(String name, [Future<Node?> Function(Future<Node?> Function())? through]) {
    final wanted = name.toLowerCase();
    Future<Node?> look() => _look(name, [if (RegExp(r'\.[a-z0-9]{1,8}$').hasMatch(wanted)) wanted, '$wanted.md']);
    return _found[wanted] ??= (through == null ? look() : through(look)).then<Node?>((n) => n, onError: (Object _) {
      _found.remove(wanted); // no line: asked again the next time
      return null;
    });
  }

  Future<Node?> _look(String name, List<String> names) async {
    final same = [for (final n in (await api.search(name)).named) if (!n.isDir && names.contains(n.name.toLowerCase())) n];
    return same.where((n) => n.parentId == note.parentId).firstOrNull ?? same.firstOrNull;
  }
}

const _maxPreviewBytes = 200 * 1024;

/// One line or block to draw; [goesOn] when the next row is the rest of the same paragraph.
typedef _Row = ({int depth, Block? block, Item? item, bool goesOn});

// Links, tags and the like are widgets within the words, and a note can hold tens of thousands of them. So many are made for one
// row; where a row cannot be cut the rest are words in their colour.
const _mostWithin = 100, _mostLetters = 4000;

int _within(List<Inline> parts) {
  var sum = 0;
  for (final p in parts) {
    sum += switch (p.kind) {
      InlineKind.link || InlineKind.file || InlineKind.tag || InlineKind.foot => 1,
      _ => _within(p.children),
    };
  }
  return sum;
}

/// About how much there is to make for a block.
int _weight(_Row row) => row.item != null ? 1 + _within(row.item!.parts) : _blockWeight(row.block!);
int _blockWeight(Block block) {
  var sum = 1 + _within(block.parts);
  for (final row in block.rows) {
    for (final cell in row) {
      sum += 1 + _within(cell);
    }
  }
  for (final b in block.blocks) {
    sum += _blockWeight(b);
  }
  for (final i in block.items) {
    sum += 1 + _within(i.parts);
    for (final c in i.children) {
      sum += _blockWeight(c);
    }
  }
  return sum;
}

/// A long paragraph in pieces: at the end of a line, or where its widgets are too many for one.
List<List<Inline>> _pieces(List<Inline> parts) {
  final out = <List<Inline>>[];
  var piece = <Inline>[], widgets = 0, letters = 0;
  void end() {
    if (piece.isNotEmpty) out.add(piece);
    piece = [];
    widgets = letters = 0;
  }

  for (final part in parts) {
    if (part.kind != InlineKind.text) {
      final more = _within([part]);
      if (widgets > 0 && widgets + more > _mostWithin) end();
      piece.add(part);
      widgets += more;
      letters += part.text.length;
      continue;
    }
    var rest = part.text;
    while (widgets >= _mostWithin ~/ 2 || letters + rest.length > _mostLetters) {
      final line = rest.indexOf('\n', widgets >= _mostWithin ~/ 2 ? 0 : min(rest.length, max(0, _mostLetters - letters)));
      if (line < 0) break;
      if (line > 0) piece.add(Inline(InlineKind.text, text: rest.substring(0, line)));
      end();
      rest = rest.substring(line + 1);
    }
    if (rest.isNotEmpty) piece.add(Inline(InlineKind.text, text: rest));
    letters += rest.length;
  }
  end();
  return out;
}

// Rows, so that only what is on the screen is made. A long table or paragraph goes on in pieces for the same reason.
Iterable<_Row> _flatten(List<Block> blocks, int depth) sync* {
  const most = 60;
  for (final block in blocks) {
    if (block.kind == BlockKind.table && _blockWeight(block) > most * 3) {
      var rows = [block.rows.first], weight = 0;
      for (final row in block.rows.skip(1)) {
        rows.add(row);
        for (final cell in row) {
          weight += 1 + _within(cell);
        }
        if (rows.length > most || weight > most * 10) {
          yield (depth: depth, block: Block(BlockKind.table, align: block.align, rows: rows), item: null, goesOn: false);
          (rows, weight) = ([block.rows.first], 0);
        }
      }
      if (rows.length > 1 || block.rows.length == 1) yield (depth: depth, block: Block(BlockKind.table, align: block.align, rows: rows), item: null, goesOn: false);
    } else if (block.kind == BlockKind.paragraph) {
      final pieces = _pieces(block.parts);
      for (final (i, parts) in pieces.indexed) {
        yield (depth: depth, block: pieces.length == 1 ? block : Block(BlockKind.paragraph, parts: parts), item: null, goesOn: i < pieces.length - 1);
      }
    } else if (block.kind != BlockKind.list) {
      yield (depth: depth, block: block, item: null, goesOn: false);
    } else {
      for (final item in block.items) {
        yield (depth: depth, block: null, item: item, goesOn: false);
        yield* _flatten(item.children, depth + 1);
      }
    }
  }
}

class NoteMarkdown extends StatefulWidget {
  const NoteMarkdown(this.text, {super.key, this.padding, this.footer, this.files});
  final String text;
  final EdgeInsetsGeometry? padding;
  final Widget? footer;

  /// Without them the files a note names are words.
  final NoteFiles? files;

  @override
  State<NoteMarkdown> createState() => _NoteMarkdownState();
}

class _NoteMarkdownState extends State<NoteMarkdown> {
  late var _rows = _preview(widget.text);

  @override
  void didUpdateWidget(NoteMarkdown oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.text != widget.text) _rows = _preview(widget.text);
  }

  List<_Row> _preview(String text) {
    if (text.length > _maxPreviewBytes || utf8.encode(text).length > _maxPreviewBytes) {
      // Lay out plain text in small pieces, including files with very long lines.
      return [
        for (final part in _plainChunks(text))
          (depth: 0, block: Block(BlockKind.paragraph, text: part), item: null, goesOn: false),
      ];
    }
    return _flatten(readMarkdown(text), 0).toList();
  }

  Iterable<String> _plainChunks(String text) sync* {
    var start = 0;
    while (start < text.length) {
      var end = start + 4096;
      if (end >= text.length) {
        yield text.substring(start);
        return;
      }
      final newline = text.lastIndexOf('\n', end - 1);
      if (newline >= start) {
        yield text.substring(start, newline);
        start = newline + 1;
      } else {
        // Keep UTF-16 surrogate pairs together at a hard split.
        final next = text.codeUnitAt(end);
        if (next >= 0xdc00 && next <= 0xdfff) end--;
        yield text.substring(start, end);
        start = end;
      }
    }
  }

  @override
  Widget build(BuildContext context) => SelectionArea(
    child: ListView.builder(
      padding: widget.padding,
      itemCount: _rows.length + (widget.footer == null ? 0 : 1),
      itemBuilder: (context, index) {
        if (index == _rows.length) return widget.footer!;
        final row = _rows[index];
        return _NoteRow(row, first: index == 0, files: widget.files);
      },
    ),
  );
}

/// One block of a note, or one line of a list.
class _NoteRow extends StatelessWidget {
  const _NoteRow(this.row, {this.first = false, this.files});
  final _Row row;
  final bool first;
  final NoteFiles? files;

  Future<void> _open(BuildContext context, String address) async {
    final allowed = await showDialog<bool>(context: context, builder: (c) => AlertDialog(
      title: Text(t('Open link?')),
      content: SelectableText(address, textDirection: TextDirection.ltr),
      actions: [
        TextButton(onPressed: () => Navigator.pop(c, false), child: Text(t('Cancel'))),
        FilledButton(onPressed: () => Navigator.pop(c, true), child: Text(t('Open link'))),
      ],
    ));
    if (allowed != true || !context.mounted) return;
    await guard(context, () async {
      if (await platform.invokeMethod<bool>('openBrowser', address) != true && context.mounted) {
        say(context, t('Could not open the link.'));
      }
    });
  }

  Future<void> _show(BuildContext context, String name) async {
    final n = await files!.find(name);
    if (!context.mounted) return;
    if (n != null) return files!.show(context, n);
    say(context, t('“{name}” was not found in your files.', {'name': name}), kind: Notice.warning);
  }

  InlineSpan _inWords(Widget child) => WidgetSpan(alignment: PlaceholderAlignment.baseline, baseline: TextBaseline.alphabetic, child: child);

  List<InlineSpan> _spans(BuildContext context, List<Inline> parts, _Room room) {
    final kb = context.kb;
    return [
      for (final part in parts)
        switch (part.kind) {
          InlineKind.link || InlineKind.file || InlineKind.tag || InlineKind.foot when room.widgets-- <= 0 =>
            TextSpan(text: part.kind == InlineKind.tag ? '#${part.text}' : part.text, style: TextStyle(color: kb.ink)),
          InlineKind.link => _inWords(Semantics(
            link: true,
            child: InkWell(onTap: () => _open(context, part.address!), child: Text(part.text, style: TextStyle(color: kb.ink, decoration: TextDecoration.underline, decorationColor: kb.ink))),
          )),
          InlineKind.file when files == null => TextSpan(text: part.text, style: TextStyle(color: kb.ink)),
          InlineKind.file when part.embed => WidgetSpan(child: _NotePicture(key: ValueKey(part.name), files: files!, part: part)),
          InlineKind.file => _inWords(Semantics(
            link: true,
            child: InkWell(onTap: () => _show(context, part.name), child: Text(part.text, style: TextStyle(color: kb.ink, fontWeight: FontWeight.w500))),
          )),
          InlineKind.tag => _inWords(Container(
            padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 1),
            decoration: BoxDecoration(color: kb.accentSoft, borderRadius: BorderRadius.circular(20)),
            child: Text('#${part.text}', style: TextStyle(fontSize: 13.5, color: kb.ink)),
          )),
          InlineKind.foot => WidgetSpan(alignment: PlaceholderAlignment.top, child: Text(part.text, style: TextStyle(fontSize: 11, color: kb.ink))),
          InlineKind.bold => TextSpan(style: const TextStyle(fontWeight: FontWeight.bold), children: _spans(context, part.children, room)),
          InlineKind.italic => TextSpan(style: const TextStyle(fontStyle: FontStyle.italic), children: _spans(context, part.children, room)),
          InlineKind.strike => TextSpan(style: const TextStyle(decoration: TextDecoration.lineThrough), children: _spans(context, part.children, room)),
          InlineKind.mark => TextSpan(style: const TextStyle(backgroundColor: Color(0x61FFD400)), children: _spans(context, part.children, room)),
          InlineKind.code => TextSpan(text: part.text, style: TextStyle(fontFamily: 'monospace', fontSize: 14.5, backgroundColor: kb.raised)),
          InlineKind.text => TextSpan(text: part.text),
        },
    ];
  }

  Widget _rich(BuildContext context, List<Inline> parts, {TextStyle? style, double height = 1.6, TextAlign? align, _Room? room}) =>
      Text.rich(TextSpan(children: _spans(context, parts, room ?? _Room())), textAlign: align, style: (style ?? context.type.bodyLarge)?.copyWith(height: height));

  Widget _all(List<Block> blocks) => _Within(blocks, files: files);

  Widget _line(BuildContext context, Item item) {
    final kb = context.kb, done = item.checked == true;
    return Padding(
      padding: EdgeInsetsDirectional.only(start: 2 + row.depth * 22.0, bottom: 5),
      child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
        if (item.checked case final checked?)
          Padding(padding: const EdgeInsetsDirectional.only(end: 10, top: 3),
            child: Semantics(checked: checked, child: Icon(checked ? LucideIcons.squareCheckBig : LucideIcons.square, size: 18, color: checked ? kb.accent : kb.faint)))
        else
          Container(constraints: const BoxConstraints(minWidth: 12), margin: const EdgeInsetsDirectional.only(end: 8),
            child: Text(item.number == null ? '•' : '${item.number}.', style: context.type.bodyLarge?.copyWith(height: 1.6, color: kb.muted))),
        Expanded(child: _rich(context, item.parts, style: done ? context.type.bodyLarge?.copyWith(color: kb.muted, decoration: TextDecoration.lineThrough, decorationColor: kb.muted) : null)),
      ]),
    );
  }

  Widget _block(BuildContext context, Block block) {
    final kb = context.kb, type = context.type;
    switch (block.kind) {
      case BlockKind.rule:
        return const Divider(height: 24);
      case BlockKind.code:
        return _Code(block);
      case BlockKind.quote:
        return Container(
          decoration: BoxDecoration(border: BorderDirectional(start: BorderSide(color: kb.accent, width: 3))),
          padding: const EdgeInsetsDirectional.only(start: 14),
          child: DefaultTextStyle.merge(style: TextStyle(color: kb.muted), child: _all(block.blocks)),
        );
      case BlockKind.callout:
        return _Callout(block, title: (style) => _rich(context, block.parts, style: style, height: 1.35), body: block.blocks.isEmpty ? null : _all(block.blocks));
      case BlockKind.table:
        final side = BorderSide(color: kb.line), room = _Room();
        return Align(
          alignment: AlignmentDirectional.centerStart,
          child: SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: Table(
              defaultColumnWidth: const IntrinsicColumnWidth(),
              border: TableBorder(top: side, bottom: side, left: side, right: side, horizontalInside: side, verticalInside: side, borderRadius: BorderRadius.circular(8)),
              children: [
                for (final (r, row) in block.rows.indexed)
                  TableRow(decoration: r == 0 ? BoxDecoration(color: kb.raised, borderRadius: const BorderRadius.vertical(top: Radius.circular(8))) : null, children: [
                    for (var c = 0; c < block.align.length; c++)
                      Container(
                        constraints: const BoxConstraints(minWidth: 72, maxWidth: 280),
                        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                        child: _rich(context, c < row.length ? row[c] : const [], room: room, height: 1.4, align: block.align[c], style: type.bodyMedium?.copyWith(fontWeight: r == 0 ? FontWeight.w600 : null)),
                      ),
                  ]),
              ],
            ),
          ),
        );
      case BlockKind.properties:
        return Container(
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
          decoration: BoxDecoration(border: Border.all(color: kb.line), borderRadius: BorderRadius.circular(12)),
          child: Column(children: [
            for (final (name, value) in block.values)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 3),
                child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
                  SizedBox(width: 104, child: Text(name, style: type.bodyMedium?.copyWith(color: kb.muted))),
                  Expanded(child: Text(value.isEmpty ? '–' : value, style: type.bodyMedium)),
                ]),
              ),
          ]),
        );
      case BlockKind.footnote:
        return Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Padding(padding: const EdgeInsetsDirectional.only(end: 8), child: Text(block.text, style: type.bodySmall?.copyWith(color: kb.ink))),
          Expanded(child: _rich(context, block.parts, style: type.bodySmall, height: 1.5)),
        ]);
      case BlockKind.paragraph:
        // Within a quote the words take its colour.
        final around = DefaultTextStyle.of(context).style.color;
        return _rich(context, block.parts, style: around == kb.muted ? type.bodyLarge?.copyWith(color: kb.muted) : null);
      default:
        final level = block.kind.index - BlockKind.h1.index;
        return Semantics(
          header: true,
          child: _rich(context, block.parts, height: 1.3, style: type.titleLarge?.copyWith(fontSize: const [27.0, 22.0, 19.0, 17.0, 16.0, 16.0][level], fontWeight: FontWeight.w700, letterSpacing: -.2, color: level == 5 ? kb.muted : null)),
        );
    }
  }

  @override
  Widget build(BuildContext context) {
    if (row.item case final item?) return _line(context, item);
    final block = row.block!;
    if (block.kind == BlockKind.paragraph && block.parts.isEmpty) {
      return Text(block.text, style: context.type.bodyLarge?.copyWith(height: 1.55));
    }
    final heading = block.kind.index >= BlockKind.h1.index && block.kind.index <= BlockKind.h6.index;
    return Padding(padding: EdgeInsets.only(top: heading && !first ? 14 : 0, bottom: row.goesOn ? 0 : heading ? 8 : 13), child: _block(context, block));
  }
}

/// What stands in a quote or a box: it is drawn at once and not row by row, so of a long one the beginning, and more when asked.
class _Within extends StatefulWidget {
  const _Within(this.blocks, {this.files});
  final List<Block> blocks;
  final NoteFiles? files;
  @override
  State<_Within> createState() => _WithinState();
}

class _WithinState extends State<_Within> {
  static const _most = 400;
  late var _rows = _flatten(widget.blocks, 0).toList();
  late var _shown = _further(0);

  int _further(int from) {
    var weight = 0;
    while (from < _rows.length && weight < _most) {
      weight += _weight(_rows[from++]);
    }
    return from;
  }

  @override
  void didUpdateWidget(_Within oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (identical(oldWidget.blocks, widget.blocks)) return;
    _rows = _flatten(widget.blocks, 0).toList();
    _shown = _further(0);
  }

  @override
  Widget build(BuildContext context) => Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
    for (var i = 0; i < _shown; i++) _NoteRow(_rows[i], first: i == 0, files: widget.files),
    if (_shown < _rows.length)
      TextButton(onPressed: () => setState(() => _shown = _further(_shown)), child: Text(t('Show more ({n} left)', {'n': _rows.length - _shown}))),
  ]);
}

/// Code: its language and a button to copy it over the lines, which go on to the side rather than break.
class _Code extends StatelessWidget {
  const _Code(this.block);
  final Block block;

  @override
  Widget build(BuildContext context) {
    final kb = context.kb, dark = Theme.of(context).brightness == Brightness.dark;
    final colors = {
      CodeKind.comment: kb.muted,
      CodeKind.string: dark ? const Color(0xFF6FC08D) : const Color(0xFF2E7D4F),
      CodeKind.number: dark ? const Color(0xFFE0B050) : const Color(0xFFA86A12),
      CodeKind.word: kb.ink,
    };
    return Directionality(
      textDirection: TextDirection.ltr,
      child: Container(
        width: double.infinity,
        decoration: BoxDecoration(color: kb.raised, borderRadius: BorderRadius.circular(12)),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Row(children: [
            const SizedBox(width: 14),
            Expanded(child: SelectionContainer.disabled(child: Text(block.type, style: context.type.labelMedium?.copyWith(color: kb.muted)))),
            IconButton(
              tooltip: t('Copy'),
              visualDensity: VisualDensity.compact,
              icon: Icon(LucideIcons.copy, size: 16, color: kb.muted),
              onPressed: () async {
                await Clipboard.setData(ClipboardData(text: block.text));
                if (context.mounted) say(context, t('Copied'), kind: Notice.success);
              },
            ),
          ]),
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            padding: const EdgeInsets.fromLTRB(14, 0, 14, 12),
            child: Text.rich(
              TextSpan(children: [for (final (kind, text) in coloredCode(block.text, block.type)) TextSpan(text: text, style: colors[kind] == null ? null : TextStyle(color: colors[kind]))]),
              style: context.type.bodyMedium?.copyWith(fontFamily: 'monospace', fontSize: 13.5, height: 1.5),
            ),
          ),
        ]),
      ),
    );
  }
}

/// A box with a title and a colour (`> [!tip] Title`), which may fold.
class _Callout extends StatefulWidget {
  const _Callout(this.block, {required this.title, required this.body});
  final Block block;
  final Widget Function(TextStyle?) title;
  final Widget? body;
  @override
  State<_Callout> createState() => _CalloutState();
}

class _CalloutState extends State<_Callout> {
  late bool open = widget.block.open ?? true;

  static (IconData, Color) _look(String type, KB kb) => switch (type) {
    'tip' || 'hint' || 'important' || 'abstract' || 'summary' || 'tldr' => (LucideIcons.flame, const Color(0xFF17A2AE)),
    'success' || 'check' || 'done' => (LucideIcons.circleCheck, const Color(0xFF3E9E66)),
    'question' || 'help' || 'faq' => (LucideIcons.circleQuestionMark, const Color(0xFFCB8A1D)),
    'warning' || 'caution' || 'attention' => (LucideIcons.triangleAlert, const Color(0xFFCB8A1D)),
    'failure' || 'fail' || 'missing' || 'danger' || 'error' || 'bug' => (LucideIcons.bug, kb.danger),
    'example' => (LucideIcons.list, const Color(0xFF8B63D9)),
    'quote' || 'cite' => (LucideIcons.quote, kb.muted),
    _ => (LucideIcons.info, kb.accent),
  };

  @override
  Widget build(BuildContext context) {
    final folds = widget.block.open != null;
    final (icon, tone) = _look(widget.block.type, context.kb);
    final head = Padding(
      padding: const EdgeInsets.fromLTRB(14, 11, 12, 11),
      child: Row(children: [
        Icon(icon, size: 18, color: tone),
        const SizedBox(width: 10),
        Expanded(child: widget.title(context.type.bodyLarge?.copyWith(color: tone, fontWeight: FontWeight.w600))),
        if (folds) AnimatedRotation(turns: open ? .25 : 0, duration: const Duration(milliseconds: 150), child: Icon(LucideIcons.chevronRight, size: 18, color: tone)),
      ]),
    );
    return Material(
      color: tone.withValues(alpha: .12),
      borderRadius: BorderRadius.circular(12),
      clipBehavior: Clip.antiAlias,
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        if (folds) Semantics(button: true, expanded: open, child: InkWell(onTap: () => setState(() => open = !open), child: head)) else head,
        if (open && widget.body != null) Padding(padding: const EdgeInsets.fromLTRB(14, 0, 14, 2), child: widget.body),
      ]),
    );
  }
}

/// The picture of a file the note names; another kind of file is a link to it.
class _NotePicture extends StatelessWidget {
  const _NotePicture({super.key, required this.files, required this.part});
  final NoteFiles files;
  final Inline part;

  @override
  Widget build(BuildContext context) => FutureBuilder(
    future: files.picture(part.name),
    builder: (context, found) {
      final n = found.data, words = Text(part.text, style: context.type.bodyMedium?.copyWith(color: n == null ? context.kb.muted : context.kb.ink));
      if (n == null) return words;
      if (!n.isImage) return InkWell(onTap: () => files.show(context, n), child: Row(mainAxisSize: MainAxisSize.min, children: [Icon(LucideIcons.fileText, size: 17, color: context.kb.ink), const SizedBox(width: 6), Flexible(child: words)]));
      return Semantics(
        label: part.text,
        image: true,
        child: GestureDetector(
          onTap: () => files.show(context, n),
          child: Padding(
            padding: const EdgeInsets.symmetric(vertical: 4),
            child: ConstrainedBox(
              constraints: BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * .7),
              child: ClipRRect(borderRadius: BorderRadius.circular(12), child: Image(image: thumbnailOf(files.api, n, 2048), width: part.width, fit: BoxFit.contain, errorBuilder: (_, _, _) => words)),
            ),
          ),
        ),
      );
    },
  );
}
