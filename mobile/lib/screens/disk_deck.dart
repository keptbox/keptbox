import 'dart:math';

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart' show Disk;
import '../disks.dart';
import '../i18n.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';

/// Home's disks (ADR 0044), as the owner liked the one disk's space: its free room large, "free of" its size,
/// and the thin bar of what takes the room, with the disk's name above, which one of how many it
/// is and an arrow. A tap, or a pull down that starts on it, lays them all out as rows of the same look;
/// choosing one, or pushing up, puts it in front. The drag belongs to the deck only: anywhere else Home
/// scrolls and refreshes.
class DiskDeck extends StatefulWidget {
  const DiskDeck({super.key, required this.kept, required this.disks, required this.reports, required this.space, this.unsaid = const {}});

  /// KeptBox's own disk's report, for its free room.
  final Map<String, dynamic>? kept;
  final Disks disks;

  /// The disks' own reports, as they come.
  final Map<String, Map<String, dynamic>> reports;

  /// Those whose report did not come (null: KeptBox's own): not waited for.
  final Set<String?> unsaid;

  /// Home's own look of one disk's space, the one there was before disks.
  final Widget Function(Map<String, dynamic> report) space;

  @override
  State<DiskDeck> createState() => _DiskDeckState();
}

class _Card {
  const _Card(this.id, this.name, this.free, this.total, this.online, this.detail, {this.indexing});
  final String? id;
  final String name, detail;
  final int? free, total;
  final bool online;
  final int? indexing; // its first listing goes on: what it has found (K1777)
}

/// A disk being listed, said: how many found so far (K1777).
String listing(int found) => t('Listing its files · {n} found', {'n': formatCount(found)});

/// What a disk says of itself in one line: that it is away, how far its first listing is, or its room.
String diskSays(Disk d) => !d.online ? t('Not connected') : d.indexing != null ? listing(d.indexing!) : t('{size} free', {'size': formatSize(d.free)});

class _DiskDeckState extends State<DiskDeck> {
  bool open = false;

  List<_Card> _cards() {
    final kept = widget.kept;
    return [
      _Card(null, t('KeptBox'), kept?['free_bytes'] as int?, kept?['total_bytes'] as int?, true, t('Where KeptBox keeps your files')),
      for (final d in widget.disks.list)
        _Card(
            d.nodeId,
            d.name,
            d.free,
            d.total,
            d.online,
            [
              if (!d.write) t('Reads only'),
              if (d.owner != null) t('From {name}', {'name': d.owner!}),
              t('Not in the nightly backup'),
            ].join(' · '),
            indexing: d.indexing),
    ];
  }

  void _choose(String? id) {
    setState(() => open = false);
    widget.disks.choose(id);
  }

  @override
  Widget build(BuildContext context) {
    final cards = _cards(), kb = context.kb;
    final front = cards.firstWhere((c) => c.id == widget.disks.current, orElse: () => cards.first);
    final at = cards.indexOf(front) + 1;
    final report = front.id == null ? widget.kept : widget.reports[front.id];
    return AnimatedSize(
      duration: const Duration(milliseconds: 220),
      curve: Curves.easeOut,
      alignment: Alignment.topCenter,
      child: open
          ? _CardDrag(
              key: const ValueKey('disk-deck-open'),
              onEnd: (v) {
                if (v < -150) setState(() => open = false);
              },
              child: Padding(
                padding: const EdgeInsets.fromLTRB(Gap.screen, 14, Gap.screen, 6),
                child: Column(children: [
                  for (final c in cards) _row(context, c, chosen: c == front),
                  const SizedBox(height: 6),
                  Container(width: 36, height: 4, decoration: BoxDecoration(color: kb.faint, borderRadius: BorderRadius.circular(2))),
                ]),
              ),
            )
          : _CardDrag(
              key: const ValueKey('disk-deck'),
              onEnd: (v) {
                if (v > 150) setState(() => open = true);
              },
              child: Tap(
                key: ValueKey('disk-card-${front.id ?? 'keptbox'}'),
                onTap: () => setState(() => open = true),
                label: t('{name}, change the disk', {'name': front.name}),
                borderRadius: BorderRadius.circular(14),
                child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                  // Which disk this is, and that there are more: one line, above the look there was.
                  Padding(
                    padding: const EdgeInsets.fromLTRB(Gap.screen, 14, Gap.screen, 0),
                    child: Row(children: [
                      Icon(LucideIcons.hardDrive, size: 16, color: kb.ink),
                      const SizedBox(width: 8),
                      Expanded(child: Text(front.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleSmall)),
                      Text(t('{n} of {all} disks', {'n': at, 'all': cards.length}), style: context.type.labelSmall?.copyWith(color: kb.muted)),
                      const SizedBox(width: 4),
                      Icon(LucideIcons.chevronDown, size: 16, color: kb.muted),
                    ]),
                  ),
                  // Its first listing goes on (K1777): an 8 TB disk takes long, and the person is told.
                  if (front.indexing case final found?)
                    Padding(
                      key: const ValueKey('disk-indexing'),
                      padding: const EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, 0),
                      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                        Text(listing(found), style: context.type.bodySmall?.copyWith(color: kb.muted)),
                        const SizedBox(height: 6),
                        ClipRRect(borderRadius: BorderRadius.circular(2), child: LinearProgressIndicator(minHeight: 3, color: kb.accent, backgroundColor: kb.raised)),
                      ]),
                    ),
                  if (!front.online)
                    Padding(
                      padding: const EdgeInsets.fromLTRB(Gap.screen, 18, Gap.screen, 6),
                      child: Text(t('Not connected'), style: context.type.displaySmall?.copyWith(color: kb.muted)),
                    )
                  else if (report != null)
                    widget.space(report)
                  else if (!widget.unsaid.contains(front.id))
                    const Padding(padding: EdgeInsets.fromLTRB(Gap.screen, 18, Gap.screen, 6), child: Skeleton(height: 56, radius: 6)),
                ]),
              ),
            ),
    );
  }

  // One disk laid out: its name, free of its size, and a thin bar; the one in front marked.
  Widget _row(BuildContext context, _Card c, {required bool chosen}) {
    final kb = context.kb;
    final used = c.total == null || c.free == null || c.total == 0 ? null : 1 - c.free! / c.total!;
    return Tap(
      key: ValueKey('disk-card-${c.id ?? 'keptbox'}'),
      onTap: () => _choose(c.id),
      label: c.name,
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 10),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Row(crossAxisAlignment: CrossAxisAlignment.baseline, textBaseline: TextBaseline.alphabetic, children: [
            Icon(LucideIcons.hardDrive, size: 16, color: chosen ? kb.accent : (c.online ? kb.muted : kb.faint)),
            const SizedBox(width: 8),
            Expanded(child: Text(c.name, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.titleSmall?.copyWith(color: c.online ? null : kb.muted))),
            if (!c.online)
              Text(t('Not connected'), style: context.type.bodySmall?.copyWith(color: kb.muted))
            else if (c.indexing case final found?)
              Text(listing(found), style: context.type.bodySmall?.copyWith(color: kb.muted))
            else if (c.free != null)
              Text.rich(TextSpan(children: [
                TextSpan(text: formatSize(c.free!), style: context.type.titleMedium),
                TextSpan(text: ' ${t('free of {size}', {'size': formatSize(c.total ?? 0)})}', style: context.type.bodySmall?.copyWith(color: kb.muted)),
              ])),
            if (chosen) ...[const SizedBox(width: 8), Icon(LucideIcons.check, size: 16, color: kb.ink)],
          ]),
          if (used != null && c.online) ...[
            const SizedBox(height: 8),
            ClipRRect(
              borderRadius: BorderRadius.circular(3),
              child: LinearProgressIndicator(value: used.clamp(0.0, 1.0), minHeight: 6, color: chosen ? kb.accent : kb.muted, backgroundColor: kb.raised),
            ),
          ],
          const SizedBox(height: 4),
          Text(c.detail, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.labelSmall?.copyWith(color: kb.muted)),
        ]),
      ),
    );
  }
}

/// A drag up or down that starts on the deck is the deck's: it takes the gesture after a few pixels,
/// before the page's list does (a phone's list takes it after its touch slop, and would win a tie on a
/// real phone though not in a test). Anywhere else Home scrolls and refreshes as before.
///
/// What counts is how far it went as much as how fast: a finger that pulls slowly and stops before it
/// lifts has no speed left at the end, and is as plain a pull.
class _CardDrag extends StatefulWidget {
  const _CardDrag({super.key, required this.onEnd, required this.child});
  final void Function(double velocity) onEnd;
  final Widget child;

  @override
  State<_CardDrag> createState() => _CardDragState();
}

class _CardDragState extends State<_CardDrag> {
  double _moved = 0;

  @override
  Widget build(BuildContext context) => RawGestureDetector(
        gestures: {
          VerticalDragGestureRecognizer: GestureRecognizerFactoryWithHandlers<VerticalDragGestureRecognizer>(
            () => VerticalDragGestureRecognizer(debugOwner: this),
            (r) => r
              ..gestureSettings = const DeviceGestureSettings(touchSlop: 4)
              ..onStart = ((_) => _moved = 0)
              ..onUpdate = ((d) => _moved += d.primaryDelta ?? 0)
              ..onEnd = (d) {
                final v = d.primaryVelocity ?? 0;
                // 40 pixels count as a pull, at any speed; otherwise the speed says which way.
                widget.onEnd(_moved.abs() > 40 ? _moved.sign * max(v.abs(), 1000) : v);
              },
          ),
        },
        child: widget.child,
      );
}
