import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';

import '../api.dart';
import '../i18n.dart';
import '../phone_delete.dart';
import '../phone_media.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'viewer.dart' show openFile;

/// The photos and films that take most room on this phone, whether KeptBox has each, and a way to delete them from the
/// phone alone (the owner, 2026-12-23: the largest files of the server were no help for that).
class PhoneLargestScreen extends StatefulWidget {
  const PhoneLargestScreen({super.key, required this.api});
  final Api api;

  /// As many as anyone goes through.
  static const most = 300;
  @override
  State<PhoneLargestScreen> createState() => _PhoneLargestScreenState();
}

class _PhoneLargestScreenState extends State<PhoneLargestScreen> {
  List<PhonePhoto>? items;
  PhotoStatus status = PhotoStatus({}, {}, {});
  final chosen = <String>{};
  bool failed = false;

  @override
  void initState() {
    super.initState();
    _load();
  }

  Future<void> _load() async {
    try {
      final phone = PhoneLibrary.instance;
      if (!await phone.access(ask: true)) throw Exception('no access');
      final read = PhotoStatus.read();
      final all = <PhonePhoto>[];
      for (final video in [true, false]) {
        for (PhonePhoto? last;;) {
          final page = await phone.page(video, null, last, 2000);
          if (page.isEmpty || page.last.asset == last?.asset) break;
          all.addAll(page);
          last = page.last;
        }
      }
      all.sort((a, b) => b.size.compareTo(a.size));
      final said = await read;
      if (!mounted) return;
      setState(() {
        status = said;
        items = all.take(PhoneLargestScreen.most).toList();
        chosen.retainAll({for (final p in items!) p.asset});
        failed = false;
      });
    } on Exception {
      if (!mounted) return;
      setState(() {
        items ??= const [];
        failed = true;
      });
    }
  }

  bool _safe(PhonePhoto p) => status.nodeOf(p.asset, p.size) != null;

  Future<void> _delete() async {
    final going = [for (final p in items!) if (chosen.contains(p.asset)) p], only = going.where((p) => !_safe(p)).length;
    PhoneDelete.instance.begin();
    final trash = await PhoneDelete.instance.hasTrash();
    if (!mounted) return;
    if (only > 0 && !await askSure(context,
        title: only == 1 ? t('One of these is only on this phone') : t('{n} of these are only on this phone', {'n': only}),
        body: trash ? t('KeptBox has no copy of them. The phone\'s trash keeps them for 30 days, then they are gone.') : t('KeptBox has no copy of them, and this phone has no trash: they are gone for good.'),
        confirm: t('Delete'),
        danger: true)) {
      return;
    }
    if (!mounted) return;
    // Those KeptBox has are compared first, as everywhere else: what it does not surely hold is asked about.
    final safe = {for (final p in going) if (_safe(p)) status.nodeOf(p.asset, p.size)!: p.asset};
    var go = <String>{};
    if (safe.isNotEmpty) {
      final sure = await mayGo(context, widget.api, safe, toTrash: trash, others: only);
      if (sure == null || !mounted) return;
      go = {for (final id in sure) safe[id]!};
    }
    final phone = {for (final p in going) if (!_safe(p) || go.contains(p.asset)) p.asset: p.asset};
    if (await afterDelete(context, (phone: phone, toTrash: trash), phone.keys.toSet()) > 0 && mounted) {
      setState(chosen.clear);
      await _load();
    }
  }

  @override
  Widget build(BuildContext context) {
    final kb = context.kb, list = items;
    final bytes = list == null ? 0 : [for (final p in list) if (chosen.contains(p.asset)) p.size].fold<int>(0, (a, b) => a + b);
    return Scaffold(
      appBar: AppBar(
        leading: IconButton(tooltip: t('Back'), icon: const Icon(LucideIcons.chevronLeft), onPressed: () => Navigator.maybePop(context)),
        titleSpacing: 0,
        title: Text(t('Largest on this phone')),
      ),
      body: list == null
          ? const Center(child: CircularProgressIndicator())
          : list.isEmpty
              ? Empty(icon: LucideIcons.images, title: failed ? t('Cannot read photos on this phone') : t('No photos yet'))
              : ListView.builder(
                  itemCount: list.length,
                  itemBuilder: (_, i) {
                    final p = list[i], safe = _safe(p), on = chosen.contains(p.asset);
                    void flip() => setState(() => on ? chosen.remove(p.asset) : chosen.add(p.asset));
                    return ListTile(
                      key: ValueKey(p.asset),
                      leading: Tap(
                        label: t('Open'),
                        onTap: () => openFile(context, widget.api, [p], p),
                        child: ClipRRect(borderRadius: BorderRadius.circular(8), child: SizedBox.square(dimension: 52, child: PhoneThumb(p.asset, p.video))),
                      ),
                      title: FileName(p.name, style: context.type.bodyMedium),
                      subtitle: Row(children: [
                        Text(formatSize(p.size), style: context.type.bodySmall?.copyWith(fontWeight: FontWeight.w600, color: kb.text)),
                        const SizedBox(width: 8),
                        Icon(safe ? LucideIcons.cloudCheck : LucideIcons.smartphone, size: 14, color: safe ? kb.success : kb.muted),
                        const SizedBox(width: 4),
                        Expanded(child: Text(safe ? t('Also in KeptBox') : t('Only on this phone'), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodySmall)),
                      ]),
                      trailing: Checkbox(value: on, onChanged: (_) => flip()),
                      onTap: flip,
                    );
                  },
                ),
      bottomNavigationBar: chosen.isEmpty
          ? null
          : SafeArea(
              child: Padding(
                padding: const EdgeInsets.fromLTRB(Gap.screen, 8, Gap.screen, 12),
                child: FilledButton.icon(
                  key: const ValueKey('phone-largest-delete'),
                  style: FilledButton.styleFrom(minimumSize: const Size.fromHeight(48)),
                  icon: const Icon(LucideIcons.trash2, size: 18),
                  label: Text(t('Delete from this phone · {size}', {'size': formatSize(bytes)})),
                  onPressed: _delete,
                ),
              ),
            ),
    );
  }
}
