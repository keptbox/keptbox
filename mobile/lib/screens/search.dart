import 'dart:async';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'files.dart';
import 'search_filters.dart';
import 'shell.dart';
import 'viewer.dart';

/// Search in everything, wherever it is begun from.
Future<void> openSearch(BuildContext context, App app, {VoidCallback? changed}) => Navigator.push(
      context,
      SearchRoute(SearchPage(
        app.api,
        (n) => n.isDir ? openFolder(context, app.api, app, n) : openFile(context, app.api, [n], n, onChanged: changed),
        (n) => revealInFolder(context, app.api, app, n, climbs: false),
      )),
    );

/// There with the first frame (the owner, 2026-12-24): Flutter's own search page came in over 300 ms and gave its field
/// the keyboard only after that.
class SearchRoute extends PageRouteBuilder<void> {
  SearchRoute(Widget page) : super(pageBuilder: (_, _, _) => page, transitionDuration: Duration.zero, reverseTransitionDuration: const Duration(milliseconds: 120), transitionsBuilder: (_, a, _, child) => FadeTransition(opacity: a, child: child));
}

typedef _Found = ({List<Node> named, List<({Node node, String around})> inside});

class SearchPage extends StatefulWidget {
  const SearchPage(this.api, this.open, this.reveal, {super.key});
  final Api api;
  final Future<void> Function(Node) open, reveal;
  @override
  State<SearchPage> createState() => _SearchPageState();
}

class _SearchPageState extends State<SearchPage> {
  final _field = TextEditingController();
  final _focus = FocusNode();
  var _filters = const SearchFilters(); // what the search is narrowed to (K7204)
  final _known = <String, _Found>{}; // answers of this visit, shown at once while they are asked for again
  _Found? _found;
  Object? _error;
  Timer? _rest;
  int _turn = 0; // only the newest question's answer counts
  bool _asking = false;

  @override
  void dispose() {
    _rest?.cancel();
    _field.dispose();
    _focus.dispose();
    super.dispose();
  }

  /// [typing]: more letters may come, so it waits a moment; one letter alone is not asked for then.
  void _ask({bool typing = false}) {
    _rest?.cancel();
    final turn = ++_turn, q = _field.text.trim(), f = _filters;
    if (!f.narrows && q.length < (typing ? 2 : 1)) {
      return setState(() {
        _asking = false;
        _found = _error = null;
      });
    }
    final key = '$q ${f.params}', known = _known[key];
    setState(() {
      _asking = true;
      if (known != null) {
        _found = known;
        _error = null;
      }
    });
    Future<void> go() async {
      _Found? found;
      Object? error;
      try {
        found = _known[key] = await widget.api.search(q, f.params);
      } catch (e) {
        error = e;
      }
      if (!mounted || turn != _turn) return;
      setState(() {
        _asking = false;
        _error = error;
        if (found != null) _found = found;
      });
    }

    typing ? _rest = Timer(const Duration(milliseconds: 150), go) : go();
  }

  Future<void> _choose() async {
    final chosen = await chooseSearchFilters(context, _filters);
    if (chosen != null && mounted) _narrow(chosen);
  }

  void _narrow(SearchFilters f) {
    _filters = f;
    _ask();
  }

  // A song found plays on with the songs of its own folder, in the order lists have, not only the
  // matches nor the folder open behind.
  Future<void> _song(Node n) async {
    var around = [n];
    try {
      around = sorted(await widget.api.children(n.parentId!), SortOrder.instance.key, SortOrder.instance.down);
    } catch (_) {} // without the server: the song alone, from the phone if it has it
    if (mounted) await openFile(context, widget.api, around, n);
  }

  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    OutlineInputBorder border([BorderSide side = BorderSide.none]) => OutlineInputBorder(borderRadius: BorderRadius.circular(13), borderSide: side);
    return Scaffold(
      appBar: AppBar(
        leading: IconButton(tooltip: MaterialLocalizations.of(context).backButtonTooltip, icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.pop(context)),
        titleSpacing: 0,
        // A field of its own size in the bar (K1013): the app's form fields are tall and boxed.
        title: TextField(
          controller: _field,
          focusNode: _focus,
          autofocus: true,
          textInputAction: TextInputAction.search,
          style: const TextStyle(fontSize: 15),
          decoration: InputDecoration(
            hintText: t('Search in KeptBox'),
            hintStyle: TextStyle(color: kb.faint),
            filled: true,
            fillColor: kb.raised,
            isDense: true,
            contentPadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
            border: border(),
            enabledBorder: border(),
            focusedBorder: border(BorderSide(color: kb.accent)),
          ),
          onChanged: (_) => _ask(typing: true),
          onSubmitted: (_) => _ask(),
        ),
        actions: [
          // The filters (K7204): accent while any is on. No X: the arrow is the way out (the owner, 2026-12-12).
          IconButton(
            key: const ValueKey('search-filters'),
            tooltip: t('Search filters'),
            isSelected: _filters.any,
            icon: Icon(LucideIcons.slidersHorizontal, color: _filters.any ? kb.accent : null),
            onPressed: _choose,
          ),
        ],
        bottom: PreferredSize(preferredSize: const Size.fromHeight(2), child: SizedBox(height: 2, child: _asking ? LinearProgressIndicator(minHeight: 2, color: kb.accent, backgroundColor: Colors.transparent) : null)),
      ),
      body: Column(children: [_chips(), Expanded(child: _list())]),
    );
  }

  // The chosen filters, each a chip that takes it away.
  Widget _chips() => _filters.chips.isEmpty
      ? const SizedBox()
      : Padding(
          padding: const EdgeInsets.fromLTRB(12, 8, 12, 4),
          child: Align(
            alignment: AlignmentDirectional.centerStart,
            child: Wrap(spacing: 8, runSpacing: 6, children: [
              for (final (label, without) in _filters.chips)
                InputChip(
                  label: Text(label),
                  visualDensity: VisualDensity.compact,
                  deleteButtonTooltipMessage: t('Remove filter: {name}', {'name': label}),
                  onDeleted: () => _narrow(without),
                ),
            ]),
          ),
        );

  Widget _list() {
    if (_error != null) return Center(child: Text('$_error'));
    if (_found == null) return const SizedBox();
    final (:named, :inside) = _found!;
    if (named.isEmpty && inside.isEmpty) return Empty(icon: LucideIcons.searchX, title: t('Nothing found'));
    return ListView.builder(
      keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
      itemCount: named.length + (inside.isEmpty ? 0 : inside.length + 1),
      itemBuilder: (context, i) {
        if (i < named.length) return _hit(named[i], last: i == named.length - 1);
        final k = i - named.length - 1;
        if (k < 0) return Padding(padding: const EdgeInsets.fromLTRB(Gap.screen, 18, Gap.screen, 6), child: Text(t('Inside files'), style: context.type.titleSmall));
        // Larger, and with the words around: a photo is known by its picture, not its name.
        return _hit(inside[k].node, around: inside[k].around, last: k == inside.length - 1);
      },
    );
  }

  Widget _hit(Node n, {String? around, required bool last}) => FileTile(
        divideAfter: !last,
        api: widget.api,
        node: n,
        large: around != null,
        detail: around,
        onTap: () => kindOf(n) == Kind.audio && n.parentId != null ? _song(n) : widget.open(n),
        action: n.parentId == null
            ? null
            : IconButton(
                tooltip: t('Show in folder'),
                icon: Icon(LucideIcons.folderOpen, size: 19, color: context.kb.faint),
                // Over the search, not in its place: back comes to it, its words and what it found
                // (the owner, 2026-12-09).
                onPressed: () => widget.reveal(n),
              ),
      );
}
