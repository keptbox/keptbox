import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';

/// What a search is narrowed to (K7204, the owner's wish of 2026-12-12), as on the web: folders or a kind of
/// file, endings, a least size, changed within some days, and hidden files left out. Hidden files are
/// searched too unless left out.
@immutable
class SearchFilters {
  const SearchFilters({this.type = '', this.ext = '', this.minSize = 0, this.sinceDays = 0, this.noHidden = false});
  final String type, ext;
  final int minSize, sinceDays;
  final bool noHidden;

  /// The kinds the server takes for `type`, with their names.
  static const types = [
    ('folders', 'Folders'),
    ('images', 'Photos'),
    ('videos', 'Videos'),
    ('audio', 'Audio and music'),
    ('documents', 'Documents'),
    ('archives', 'Archives'),
    ('other', 'Other'),
  ];
  static const sizes = [0, 1 << 20, 10 << 20, 100 << 20, 1 << 30];
  static const ages = [0, 1, 7, 30, 365];

  /// The endings as the server takes them: lower case, without dots, by commas.
  String get endings => ext.split(RegExp(r'[\s,;]+')).map((x) => x.trim().replaceFirst(RegExp(r'^\.+'), '').toLowerCase()).where((x) => x.isNotEmpty).join(',');

  /// Whether a filter narrows by itself, so that the name may be empty. Leaving hidden files out does not.
  bool get narrows => type.isNotEmpty || endings.isNotEmpty || minSize > 0 || sinceDays > 0;
  bool get any => narrows || noHidden;

  Map<String, String> get params => {
        if (type.isNotEmpty) 'type': type,
        if (endings.isNotEmpty) 'ext': endings,
        if (minSize > 0) 'min_size': '$minSize',
        if (sinceDays > 0) 'since_days': '$sinceDays',
        if (noHidden) 'no_hidden': '1',
      };

  SearchFilters copyWith({String? type, String? ext, int? minSize, int? sinceDays, bool? noHidden}) =>
      SearchFilters(type: type ?? this.type, ext: ext ?? this.ext, minSize: minSize ?? this.minSize, sinceDays: sinceDays ?? this.sinceDays, noHidden: noHidden ?? this.noHidden);

  static String ageName(int days) => switch (days) {
        0 => t('Any time'),
        1 => t('Today'),
        365 => t('Last year'),
        _ => t('Last {n} days', {'n': '$days'}),
      };

  /// The chosen filters as chips, each with the filters it leaves when taken away.
  List<(String, SearchFilters)> get chips => [
        if (type.isNotEmpty) (t(types.firstWhere((k) => k.$1 == type, orElse: () => (type, type)).$2), copyWith(type: '')),
        if (endings.isNotEmpty) (endings.split(',').map((x) => '.$x').join(' '), copyWith(ext: '')),
        if (minSize > 0) (t('At least {size}', {'size': formatSize(minSize)}), copyWith(minSize: 0)),
        if (sinceDays > 0) (sinceDays == 1 ? t('Changed today') : t('Changed in the last {n} days', {'n': '$sinceDays'}), copyWith(sinceDays: 0)),
        if (noHidden) (t('Without hidden files'), copyWith(noHidden: false)),
      ];

  @override
  bool operator ==(Object other) => other is SearchFilters && other.type == type && other.endings == endings && other.minSize == minSize && other.sinceDays == sinceDays && other.noHidden == noHidden;
  @override
  int get hashCode => Object.hash(type, endings, minSize, sinceDays, noHidden);
}

/// The filters to choose from, in a panel from the bottom; what was chosen, or null when let be.
Future<SearchFilters?> chooseSearchFilters(BuildContext context, SearchFilters now) => showPanel<SearchFilters>(context, (c) => _FiltersPanel(now));

class _FiltersPanel extends StatefulWidget {
  const _FiltersPanel(this.start);
  final SearchFilters start;
  @override
  State<_FiltersPanel> createState() => _FiltersPanelState();
}

class _FiltersPanelState extends State<_FiltersPanel> {
  late var f = widget.start;
  late final ext = TextEditingController(text: widget.start.ext);

  @override
  void dispose() {
    ext.dispose();
    super.dispose();
  }

  Widget _heading(String text) => Padding(
        padding: const EdgeInsets.fromLTRB(2, 16, 2, 8),
        child: Text(text.toUpperCase(), style: context.type.labelSmall?.copyWith(color: context.kb.muted, letterSpacing: .6)),
      );

  Widget _choice(String key, String label, bool on, VoidCallback pick) =>
      ChoiceChip(key: ValueKey(key), showCheckmark: false, visualDensity: VisualDensity.compact, label: Text(label), selected: on, onSelected: (_) => setState(pick));

  @override
  Widget build(BuildContext context) => SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(18, 0, 18, 12),
        child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          Row(children: [
            Icon(LucideIcons.slidersHorizontal, size: 19, color: context.kb.accent),
            const SizedBox(width: 10),
            Expanded(child: Text(t('Search filters'), style: context.type.titleMedium)),
            TextButton(
              key: const ValueKey('filters-clear'),
              onPressed: () => setState(() {
                f = const SearchFilters();
                ext.clear();
              }),
              child: Text(t('Clear filters')),
            ),
          ]),
          _heading(t('Kind')),
          Wrap(spacing: 8, runSpacing: 8, children: [
            _choice('kind-', t('Anything'), f.type.isEmpty, () => f = f.copyWith(type: '')),
            for (final (v, name) in SearchFilters.types) _choice('kind-$v', t(name), f.type == v, () => f = f.copyWith(type: v)),
          ]),
          _heading(t('File endings')),
          TextField(
            key: const ValueKey('filters-ext'),
            controller: ext,
            autocorrect: false,
            enableSuggestions: false,
            decoration: const InputDecoration(hintText: 'pdf, docx', isDense: true),
            onChanged: (v) => f = f.copyWith(ext: v),
          ),
          _heading(t('At least')),
          Wrap(spacing: 8, runSpacing: 8, children: [
            for (final s in {...SearchFilters.sizes, f.minSize}) _choice('size-$s', s == 0 ? t('Any size') : formatSize(s), f.minSize == s, () => f = f.copyWith(minSize: s)),
          ]),
          _heading(t('Changed')),
          Wrap(spacing: 8, runSpacing: 8, children: [
            for (final d in {...SearchFilters.ages, f.sinceDays}) _choice('age-$d', SearchFilters.ageName(d), f.sinceDays == d, () => f = f.copyWith(sinceDays: d)),
          ]),
          const SizedBox(height: 8),
          Row(children: [
            Icon(LucideIcons.eyeOff, size: 17, color: context.kb.muted),
            const SizedBox(width: 10),
            Expanded(child: Text(t('Search hidden files too'), style: context.type.bodyMedium)),
            Switch(key: const ValueKey('filters-hidden'), value: !f.noHidden, onChanged: (v) => setState(() => f = f.copyWith(noHidden: !v))),
          ]),
          const SizedBox(height: 8),
          FilledButton.icon(
            key: const ValueKey('filters-apply'),
            onPressed: () => Navigator.pop(context, f.copyWith(ext: ext.text)),
            icon: const Icon(LucideIcons.search, size: 18),
            label: Text(t('Search')),
          ),
        ]),
      );
}
