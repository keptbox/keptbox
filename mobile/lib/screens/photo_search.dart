import 'dart:async';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../photo_list.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'albums.dart' show AlbumScreen, FaceCircle, PersonScreen;
import 'photos.dart';
import 'server_page.dart';
import 'shell.dart' show App;

/// Letters as they are compared: small, and without what Turkish and others put on them, so that "mayis" finds Mayıs.
String plainLetters(String s) {
  const marked = 'ıİşŞğĞüÜöÖçÇâîûáàäãåéèêëíìïñóòôõúùýßøæ', plain = 'iissgguuooccaiuaaaaaeeeeiiinoooouuysoa';
  final out = StringBuffer();
  for (final c in s.toLowerCase().replaceAll('\u0307', '').split('')) {
    final i = marked.indexOf(c);
    out.write(i < 0 ? c : plain[i]);
  }
  return out.toString();
}

typedef PhotoDate = ({int? year, int? month, int? day});

/// The day, month or year a search is for, as people write them: "2024", "mayıs", "may 2024", "23 mayıs 2024",
/// "23.5.2024". Null when it is no date. [months]: their names, January first.
PhotoDate? photoDate(String q, List<String> months) {
  final numbers = RegExp(r'^(\d{1,2})[./-](\d{1,2})[./-](\d{4})$').firstMatch(q.trim());
  bool real(int? month, int? day) => (month == null || month >= 1 && month <= 12) && (day == null || day >= 1 && day <= 31);
  if (numbers != null) {
    final day = int.parse(numbers[1]!), month = int.parse(numbers[2]!);
    return real(month, day) ? (year: int.parse(numbers[3]!), month: month, day: day) : null;
  }
  int? year, month, day;
  final names = [for (final m in months) plainLetters(m)];
  for (final word in plainLetters(q).split(RegExp(r'[\s,]+')).where((w) => w.isNotEmpty)) {
    final n = int.tryParse(word.replaceFirst(RegExp(r'\.$'), ''));
    if (n != null && word.length == 4 && n >= 1900 && n < 2200 && year == null) {
      year = n;
    } else if (n != null && n <= 31 && n > 0 && day == null) {
      day = n;
    } else {
      final at = word.length < 3 ? -1 : names.indexWhere((m) => m.startsWith(word));
      if (at < 0 || month != null) return null;
      month = at + 1;
    }
  }
  if (year == null && month == null || day != null && month == null) return null;
  return (year: year, month: month, day: day);
}

bool onDate(Node n, PhotoDate d) {
  final at = n.when;
  return (d.year ?? at.year) == at.year && (d.month ?? at.month) == at.month && (d.day ?? at.day) == at.day;
}

/// The photos and films a search finds, newest first: by date and name in the list this phone keeps, at once, and by
/// name and by the words in the picture on the server. [onPart] hears the first of these while the second is asked.
Future<({List<Node> found, bool away})> findPhotos(Api api, String q, {required List<String> months, void Function(List<Node>)? onPart}) async {
  final date = photoDate(q, months), words = plainLetters(q).split(RegExp(r'\s+')).where((w) => w.isNotEmpty).toList();
  final found = <String, Node>{};
  List<Node> inOrder() => found.values.toList()..sort((a, b) => b.when.compareTo(a.when));
  for (final kind in ['images', 'videos']) {
    for (final n in await PhotoList.of(api, kind).kept() ?? const <Node>[]) {
      if (date != null && onDate(n, date)) {
        found[n.id] = n;
      } else {
        final name = plainLetters(n.name);
        if (words.every(name.contains)) found[n.id] = n;
      }
    }
  }
  if (found.isNotEmpty) onPart?.call(inOrder());
  try {
    for (final part in await Future.wait([for (final kind in ['images', 'videos']) api.search(q, {'type': kind, 'limit': '500'})])) {
      for (final n in [...part.named, for (final h in part.inside) h.node]) {
        found.putIfAbsent(n.id, () => n);
      }
    }
  } on ApiError catch (e) {
    if (e.status != 0 && e.status < 500) rethrow;
    return (found: inOrder(), away: true);
  }
  return (found: inOrder(), away: false);
}

/// Search in Photos (the owner, 2026-12-23): what is found is shown as photos, with all that the Photos page does.
class PhotoSearchScreen extends StatefulWidget {
  const PhotoSearchScreen({super.key, required this.app});
  final App app;

  /// How long after the last letter it looks.
  static const pause = Duration(milliseconds: 300);
  @override
  State<PhotoSearchScreen> createState() => _PhotoSearchScreenState();
}

class _PhotoSearchScreenState extends State<PhotoSearchScreen> {
  final words = TextEditingController();
  final changed = ValueNotifier(0);
  String query = '';
  bool looking = false, away = false;
  Timer? _soon;
  Completer<void> _other = Completer(); // another search is wanted: this one is not waited for
  List<FacePerson> people = const [];
  List<ServerAlbum> albums = const [];
  ({bool on, int read, int photos})? text; // the words in photos, as the server says to who runs it

  Api get api => widget.app.api;

  @override
  void initState() {
    super.initState();
    unawaited(api.people().then((p) => mounted ? setState(() => people = [for (final x in p.$2) if (x.name.isNotEmpty) x]) : null, onError: (_) {}));
    unawaited(api.albums().then((a) => mounted ? setState(() => albums = a) : null, onError: (_) {}));
    unawaited(_text());
  }

  // An older server, or no line: nothing is said of it.
  Future<void> _text() async {
    if (!widget.app.me.isAdmin) return;
    try {
      final j = await api.adminPhotoText();
      if (mounted) setState(() => text = (on: j['on'] == true, read: (j['read'] as num?)?.toInt() ?? 0, photos: (j['photos'] as num?)?.toInt() ?? 0));
    } on ApiError {
      // As above.
    }
  }

  // Off, or not through with the photos: said here, where one looks for the words in them (the owner, 2026-12-23). It is
  // turned on in its own place, a tap away.
  Widget _words() => switch (text) {
        final w? when !w.on || w.read < w.photos => Tap(
            key: const ValueKey('photo-search-text'),
            onTap: () async {
              await Navigator.push(context, MaterialPageRoute<void>(builder: (_) => ServerPage(app: widget.app)));
              if (mounted) await _text();
            },
            child: Padding(
              padding: const EdgeInsets.fromLTRB(Gap.screen, 10, Gap.screen, 10),
              child: Row(children: [
                Icon(LucideIcons.scanText, size: 20, color: context.kb.accent),
                const SizedBox(width: 12),
                Expanded(
                  child: Text(
                    w.on
                        ? t('Reading the words in photos: {n} of {total}', {'n': formatCount(w.read), 'total': formatCount(w.photos)})
                        : t('Words in photos are not read yet.'),
                    style: context.type.bodySmall,
                  ),
                ),
                const SizedBox(width: 10),
                if (w.on) Icon(LucideIcons.chevronRight, size: 17, color: context.kb.faint) else Text(t('Turn on'), style: context.type.labelLarge?.copyWith(color: context.kb.ink)),
              ]),
            ),
          ),
        _ => const SizedBox(),
      };

  @override
  void dispose() {
    _soon?.cancel();
    words.dispose();
    changed.dispose();
    super.dispose();
  }

  void _typed(String text, {bool now = false}) {
    _soon?.cancel();
    _soon = Timer(now ? Duration.zero : PhotoSearchScreen.pause, () {
      final q = text.trim();
      if (!mounted || q == query) return;
      _other.complete();
      _other = Completer();
      setState(() {
        query = q;
        looking = q.length > 1;
      });
      changed.value++;
    });
  }

  Future<List<Node>> _load(void Function(List<Node>)? onPart) async {
    final q = query;
    if (q.length < 2) return const [];
    final local = MaterialLocalizations.of(context);
    final months = [for (var m = 1; m <= 12; m++) local.formatMonthYear(DateTime(2024, m)).replaceAll(RegExp(r'[\d]+'), '').trim()];
    try {
      final got = await Future.any([findPhotos(api, q, months: months, onPart: onPart), _other.future.then((_) => null)]);
      if (got != null && mounted && q == query) setState(() => away = got.away);
      return got?.found ?? const [];
    } finally {
      if (mounted && q == query) setState(() => looking = false);
    }
  }

  // Someone or an album of that name: the way to all of their photos.
  Widget _named() {
    final q = plainLetters(query);
    final who = q.length < 2 ? const <FacePerson>[] : [for (final p in people) if (plainLetters(p.name).contains(q)) p];
    final where = q.length < 2 ? const <ServerAlbum>[] : [for (final a in albums) if (plainLetters(a.name).contains(q)) a];
    if (who.isEmpty && where.isEmpty) return const SizedBox();
    void open(Widget page) => Navigator.push(context, MaterialPageRoute<void>(builder: (_) => page));
    return SizedBox(
      height: 48,
      child: ListView(scrollDirection: Axis.horizontal, padding: const EdgeInsets.symmetric(horizontal: Gap.screen), children: [
        for (final p in who)
          Padding(
            padding: const EdgeInsetsDirectional.only(end: 8),
            child: ActionChip(avatar: FaceCircle(api: api, face: p.cover, size: 24), label: Text(p.name), onPressed: () => open(PersonScreen(app: widget.app, person: p))),
          ),
        for (final a in where)
          Padding(
            padding: const EdgeInsetsDirectional.only(end: 8),
            child: ActionChip(avatar: const Icon(LucideIcons.bookImage, size: 18), label: Text(a.name), onPressed: () => open(AlbumScreen(app: widget.app, album: a))),
          ),
      ]),
    );
  }

  @override
  Widget build(BuildContext context) {
    final kb = context.kb, asked = query.length > 1;
    final border = OutlineInputBorder(borderRadius: BorderRadius.circular(13), borderSide: BorderSide.none);
    return Scaffold(
      body: SafeArea(
        bottom: false,
        child: Column(children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(4, 8, Gap.screen, 6),
            child: Row(children: [
              IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.maybePop(context)),
              Expanded(
                child: TextField(
                  key: const ValueKey('photo-search'),
                  controller: words,
                  autofocus: true,
                  onChanged: _typed,
                  onSubmitted: (s) => _typed(s, now: true),
                  textInputAction: TextInputAction.search,
                  style: const TextStyle(fontSize: 15),
                  decoration: InputDecoration(
                    hintText: t('Search in Photos'),
                    prefixIcon: Icon(LucideIcons.search, size: 18, color: kb.muted),
                    filled: true,
                    fillColor: kb.raised,
                    isDense: true,
                    contentPadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 12),
                    border: border,
                    enabledBorder: border,
                    focusedBorder: border.copyWith(borderSide: BorderSide(color: kb.accent)),
                    suffixIcon: ValueListenableBuilder(
                      valueListenable: words,
                      builder: (_, v, _) => v.text.isEmpty
                          ? const SizedBox()
                          : IconButton(
                              tooltip: t('Clear'),
                              icon: Icon(LucideIcons.x, size: 17, color: kb.muted),
                              onPressed: () {
                                words.clear();
                                _typed('', now: true);
                              },
                            ),
                    ),
                  ),
                ),
              ),
            ]),
          ),
          SizedBox(height: 2, child: looking ? const LinearProgressIndicator(minHeight: 2) : null),
          _named(),
          _words(),
          if (away && asked)
            Padding(
              padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 4),
              child: Text(t('No connection: only names and dates are searched.'), style: context.type.bodySmall?.copyWith(color: kb.muted)),
            ),
          Expanded(
            child: PhotosScreen(
              app: widget.app,
              source: PhotoSource(
                title: t('Search in Photos'),
                bare: true,
                changes: changed,
                load: _load,
                emptyIcon: asked ? LucideIcons.searchX : LucideIcons.search,
                emptyTitle: !asked ? t('Search in Photos') : looking ? t('Searching…') : t('Nothing found'),
                empty: asked ? '' : t('The words in a picture, a date such as “May 2024”, a person, an album or a file name.'),
              ),
            ),
          ),
        ]),
      ),
    );
  }
}
