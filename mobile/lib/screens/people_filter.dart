import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'share_sheet.dart' show rightsSentence;

/// One thing shared, with whose it is (D5, K1016): drawn with or without that person, as the list is of
/// everyone or of one.
class SharedThing {
  const SharedThing({required this.person, required this.build, this.text = ''});
  final String person;

  /// What a search finds it by, besides whose it is: its name (K1203).
  final String text;
  final Widget Function(BuildContext context, bool withPerson) build;
}

/// People as round pictures along the top, everyone first; a tap shows only that person's things in the
/// list under them, one flat list with no parts to open (the owner's D5, K1016).
class PeopleFilter extends StatefulWidget {
  const PeopleFilter({super.key, required this.people, required this.things, this.onRefresh, this.bottom = 120});
  final List<({String key, String name})> people;
  final List<SharedThing> things;
  final Future<void> Function()? onRefresh;
  final double bottom;
  @override
  State<PeopleFilter> createState() => _PeopleFilterState();
}

class _PeopleFilterState extends State<PeopleFilter> {
  String? chosen; // null: everyone
  String query = ''; // by name or by whom (K1203)

  Widget _face(String? key, String name) {
    final on = chosen == key;
    return Tap(
      label: name,
      inkOnTop: true,
      borderRadius: BorderRadius.circular(14),
      onTap: () => setState(() => chosen = key),
      child: SizedBox(
        width: 68,
        child: Column(mainAxisSize: MainAxisSize.min, children: [
          AnimatedContainer(
            duration: const Duration(milliseconds: 150),
            padding: const EdgeInsets.all(2),
            decoration: BoxDecoration(shape: BoxShape.circle, border: Border.all(color: on ? context.kb.accent : Colors.transparent, width: 2)),
            child: key == null
                ? CircleAvatar(radius: 22, backgroundColor: context.kb.raised, child: Icon(LucideIcons.users, size: 20, color: context.kb.text))
                : PersonFace(name: name, radius: 22),
          ),
          const SizedBox(height: 4),
          Text(name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.labelSmall?.copyWith(color: on ? context.kb.accent : context.kb.muted, fontWeight: on ? FontWeight.w600 : FontWeight.w500)),
        ]),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final names = {for (final p in widget.people) p.key: p.name};
    final shown = [
      for (final t in widget.things)
        if ((chosen == null || t.person == chosen) && matches(query, [t.text, t.person, names[t.person] ?? ''])) t,
    ];
    final list = ListView(padding: EdgeInsets.only(top: 4, bottom: widget.bottom), children: [
      for (final t in shown) t.build(context, chosen == null),
      if (shown.isEmpty && query.isNotEmpty) Padding(padding: const EdgeInsets.all(32), child: Center(child: Text(t('Nothing found'), style: context.type.bodyMedium?.copyWith(color: context.kb.muted)))),
    ]);
    return Column(children: [
      ListSearchField(onChanged: (v) => setState(() => query = v), hint: t('Search files or people')),
      SizedBox(
        height: 86,
        child: ListView(
          key: const ValueKey('people-filter'),
          scrollDirection: Axis.horizontal,
          padding: const EdgeInsets.fromLTRB(10, 8, 10, 4),
          children: [_face(null, t('Everyone')), for (final p in widget.people) _face(p.key, p.name)],
        ),
      ),
      Divider(height: 1, color: context.kb.line),
      Expanded(child: widget.onRefresh == null ? list : RefreshIndicator(onRefresh: widget.onRefresh!, child: list)),
    ]);
  }
}

/// A person's round picture: their initial on a colour of their own.
class PersonFace extends StatelessWidget {
  const PersonFace({super.key, required this.name, this.radius = 14});
  final String name;
  final double radius;
  @override
  Widget build(BuildContext context) {
    final hue = (name.toLowerCase().codeUnits.fold(0, (a, b) => a * 31 + b) % 360).toDouble();
    return CircleAvatar(
      radius: radius,
      backgroundColor: HSLColor.fromAHSL(1, hue, .42, context.kb.isDark ? .42 : .5).toColor(),
      child: Text(name.isEmpty ? '?' : name.characters.first.toUpperCase(), style: TextStyle(color: Colors.white, fontSize: radius * .85, fontWeight: FontWeight.w600)),
    );
  }
}

/// What may be done with a thing, as icons (K1016): seeing always, downloading, adding, editing, deleting;
/// a password and an end with words. Its whole meaning is read out, in words, to a screen reader.
class RightsLine extends StatelessWidget {
  const RightsLine({super.key, this.person, this.download = true, this.add = false, this.change = false, this.delete = false, this.password = false, this.ends});
  final String? person;
  final bool download, add, change, delete, password;
  final DateTime? ends;

  @override
  Widget build(BuildContext context) {
    final kb = context.kb, small = context.type.bodySmall?.copyWith(color: kb.muted);
    Widget icon(IconData i) => Padding(padding: const EdgeInsets.only(right: 4), child: Icon(i, size: 13, color: kb.muted));
    final date = ends == null ? null : MaterialLocalizations.of(context).formatShortMonthDay(ends!);
    final said = [
      ?person,
      rightsSentence(add: add, change: change, delete: delete),
      if (password) t('Password'),
      if (date != null) t('Ends {date}', {'date': date}),
    ].join(' · ');
    return Semantics(
      label: said,
      excludeSemantics: true,
      child: Wrap(crossAxisAlignment: WrapCrossAlignment.center, spacing: 6, runSpacing: 2, children: [
        if (person != null) Row(mainAxisSize: MainAxisSize.min, children: [PersonFace(name: person!, radius: 7), const SizedBox(width: 4), Text(person!, style: small)]),
        Row(mainAxisSize: MainAxisSize.min, children: [
          icon(LucideIcons.eye),
          if (download) icon(LucideIcons.download),
          if (add) icon(LucideIcons.upload),
          if (change) icon(LucideIcons.pencil),
          if (delete) icon(LucideIcons.trash2),
        ]),
        if (password) Row(mainAxisSize: MainAxisSize.min, children: [icon(LucideIcons.lock), Text(t('Password'), style: small)]),
        if (date != null) Row(mainAxisSize: MainAxisSize.min, children: [icon(LucideIcons.calendar), Text(t('Ends {date}', {'date': date}), style: small)]),
      ]),
    );
  }
}

/// Whether any of [texts] holds what was typed, in any case (K1203).
bool matches(String query, List<String> texts) {
  final q = query.trim().toLowerCase();
  return q.isEmpty || texts.any((s) => s.toLowerCase().contains(q));
}

/// A search over a page's own list, as on the web (K1131, K1203): it filters what is on screen at once.
class ListSearchField extends StatelessWidget {
  const ListSearchField({super.key, required this.onChanged, this.hint, this.controller});
  final TextEditingController? controller;
  final ValueChanged<String> onChanged;

  /// What it searches, said in the box (K1304).
  final String? hint;
  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    final border = OutlineInputBorder(borderRadius: BorderRadius.circular(13), borderSide: BorderSide.none);
    return Padding(
      padding: const EdgeInsets.fromLTRB(Gap.screen, 6, Gap.screen, 2),
      child: TextField(
        key: const ValueKey('list-search'),
        controller: controller,
        onChanged: onChanged,
        textInputAction: TextInputAction.search,
        decoration: InputDecoration(
          hintText: hint ?? t('Search'),
          prefixIcon: Icon(LucideIcons.search, size: 18, color: kb.muted),
          filled: true,
          fillColor: kb.raised,
          isDense: true,
          contentPadding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
          border: border,
          enabledBorder: border,
          focusedBorder: border.copyWith(borderSide: BorderSide(color: kb.accent)),
        ),
      ),
    );
  }
}
