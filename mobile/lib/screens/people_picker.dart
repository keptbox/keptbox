import 'dart:async';

import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../ui/theme.dart';

/// A box for naming people on this server. From two letters on it offers up to five matches; a comma
/// or Enter takes what was typed as it is, so several can be given in one go. What is taken goes to
/// [onPick], and whoever holds the box decides what to do with it. What is still being typed stays in
/// [controller], for a button next to it to take as well.
class PeoplePicker extends StatefulWidget {
  const PeoplePicker({super.key, required this.api, required this.controller, required this.onPick, this.chosen = const {}});
  final Api api;
  final TextEditingController controller;
  final ValueChanged<String> onPick;
  final Set<String> chosen; // no need to offer those again
  @override
  State<PeoplePicker> createState() => _PeoplePickerState();
}

class _PeoplePickerState extends State<PeoplePicker> {
  List<Person> found = [];
  bool more = false;
  Timer? waiting;
  int asked = 0; // a slow answer to an older question is not looked at
  final _matches = GlobalKey();

  // With the keyboard up the sheet has little room: the matches are scrolled into sight as they come, so
  // that they are where a finger can take them (K803).
  void _show() => WidgetsBinding.instance.addPostFrameCallback((_) {
        final at = _matches.currentContext;
        if (at != null && at.mounted) Scrollable.ensureVisible(at, duration: const Duration(milliseconds: 150), alignmentPolicy: ScrollPositionAlignmentPolicy.keepVisibleAtEnd);
      });

  @override
  void dispose() {
    waiting?.cancel();
    super.dispose();
  }

  void _take(String who) {
    final name = who.trim();
    if (name.isNotEmpty) widget.onPick(name);
  }

  void _clear() {
    widget.controller.clear();
    waiting?.cancel();
    asked++;
    setState(() {
      found = [];
      more = false;
    });
  }

  Future<void> _more() async {
    final now = asked;
    try {
      final got = await widget.api.searchUsers(widget.controller.text.trim(), offset: found.length);
      if (mounted && now == asked) {
        setState(() {
          found = [...found, ...got.people];
          more = got.more;
        });
      }
    } on Exception {
      if (mounted && now == asked) setState(() => more = false);
    }
  }

  void _typed(String text) {
    if (text.contains(',')) {
      final parts = text.split(',');
      parts.take(parts.length - 1).forEach(_take);
      text = parts.last.trimLeft();
      widget.controller.text = text;
    }
    waiting?.cancel();
    final query = text.trim(), now = ++asked;
    if (query.length < 2) {
      return setState(() {
        found = [];
        more = false;
      });
    }
    waiting = Timer(const Duration(milliseconds: 200), () async {
      try {
        final got = await widget.api.searchUsers(query);
        if (mounted && now == asked) {
          setState(() {
            found = got.people;
            more = got.more;
          });
          _show();
        }
      } on Exception {
        // Asking is a help, not a need: a name can still be typed in full.
        if (mounted && now == asked) setState(() => found = []);
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final offered = found.where((p) => !widget.chosen.contains(p.username));
    return Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
      TextField(
        controller: widget.controller,
        autocorrect: false,
        enableSuggestions: false,
        textInputAction: TextInputAction.done,
        onChanged: _typed,
        onSubmitted: (text) {
          _take(text);
          _clear();
        },
        decoration: InputDecoration(labelText: t('Name or username')),
      ),
      // Part of the box as far as taps go: a tap on a name does not first close the keyboard, which
      // moved the list under the finger and lost the tap (K714). One tap takes it.
      TextFieldTapRegion(
        child: Column(key: _matches, mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          if (offered.isNotEmpty) const SizedBox(height: 6),
          for (final p in offered)
            Material(
              color: Colors.transparent,
              child: InkWell(
                borderRadius: BorderRadius.circular(10),
                onTap: () {
                  _take(p.username);
                  _clear();
                },
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 8),
                  child: Row(children: [
                    CircleAvatar(
                      radius: 17,
                      backgroundColor: context.kb.accentSoft,
                      child: Text((p.displayName.isEmpty ? p.username : p.displayName).characters.first.toUpperCase(), style: context.type.labelLarge?.copyWith(color: context.kb.accent)),
                    ),
                    const SizedBox(width: 12),
                    Expanded(
                      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
                        Text(p.displayName.isEmpty ? p.username : p.displayName, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium?.copyWith(fontWeight: FontWeight.w500)),
                        Text('@${p.username}', maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall),
                      ]),
                    ),
                    Icon(LucideIcons.plus, size: 18, color: context.kb.accent),
                  ]),
                ),
              ),
            ),
          if (more)
            TextButton.icon(onPressed: _more, icon: const Icon(LucideIcons.chevronDown, size: 18), label: Text(t('More'))),
        ]),
      ),
    ]);
  }
}
