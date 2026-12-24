import 'package:flutter/material.dart';

import '../api.dart';
import '../i18n.dart';
import '../locked_phone.dart' show LockedCopy;
import '../phone_media.dart';
import '../ui/theme.dart';
import '../ui/widgets.dart';
import 'map.dart';

void showPhotoDetails(BuildContext context, Api? api, Node node) {
  final phone = node is PhonePhoto;
  final Future<(PhotoDetails, String?)> lookup = phone
      ? PhoneLibrary.instance.details(node)
      : node is LockedCopy
      ? Future.value((PhotoDetails.fromJson(node.details), t('Only on this phone')))
      : api!.photoDetails(node).then((value) => (value, null));
  final details = lookup.then<(PhotoDetails, String?)?>((value) => value, onError: (Object _) => null);
  final parent = node.parentId;
  final folder = !phone && api != null && !node.locked && !node.ofOthers && parent != null
      ? api.node(parent).then<String?>(
          (value) => value.isDir ? (value.name.isEmpty ? t('My files') : value.name) : null,
          onError: (Object _) => null,
        )
      : null;

  showPanel(context, (c) => FutureBuilder(
    future: details,
    builder: (c, result) => FutureBuilder(
      future: folder,
      builder: (c, parent) => _PhotoInfo(
        node: node, api: api, details: result.data?.$1 ?? const PhotoDetails(),
        folder: result.data?.$2 ?? parent.data,
        loading: result.connectionState != ConnectionState.done,
        failed: result.connectionState == ConnectionState.done && !result.hasData,
      ),
    ),
  ));
}

class _PhotoInfo extends StatelessWidget {
  const _PhotoInfo({required this.node, required this.api, required this.details, required this.folder,
    required this.loading, required this.failed});

  final Node node;
  final Api? api;
  final PhotoDetails details;
  final String? folder;
  final bool loading, failed;

  String _number(num value, [int digits = 2]) =>
      value.toStringAsFixed(digits).replaceFirst(RegExp(r'\.?0+$'), '');

  String _date(BuildContext context, int ms) {
    final local = MaterialLocalizations.of(context);
    final date = DateTime.fromMillisecondsSinceEpoch(ms, isUtc: true);
    final time = local.formatTimeOfDay(TimeOfDay.fromDateTime(date),
      alwaysUse24HourFormat: MediaQuery.alwaysUse24HourFormatOf(context));
    return '${local.formatMediumDate(date)} $time';
  }

  String? _exposure(double? seconds) {
    if (seconds == null || seconds <= 0) return null;
    final reciprocal = 1 / seconds;
    final value = reciprocal.isFinite && reciprocal >= 2 && (reciprocal - reciprocal.round()).abs() < .05
        ? '1/${reciprocal.round()}' : _number(seconds, 6);
    return t('{value} s', {'value': value});
  }

  Widget _row(BuildContext c, String label, Widget value) => Padding(
    padding: const EdgeInsets.only(bottom: 10),
    child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
      Text(label, style: c.type.bodySmall?.copyWith(color: c.kb.muted)),
      value,
    ]),
  );

  @override
  Widget build(BuildContext context) {
    final PhotoDetails(:width, :height, :make, :model, :lens, :iso, :fNumber,
      :exposureTime, :focalLength, :focalLength35mm, :lat, :lon) = details;
    final taken = details.takenAt ?? (node is PhonePhoto ? null : node.takenAt);
    final item = node;
    final duration = item.mime?.startsWith('video/') == true || item is PhonePhoto && item.video
        ? details.durationMs ?? node.durationMs : null;
    final camera = model != null && make != null && model.toLowerCase().startsWith(make.toLowerCase())
        ? model : [make, model].nonNulls.join(' ');
    final focal = focalLength == null ? null : t('{value} mm', {'value': _number(focalLength)});
    final equivalent = focalLength35mm == null ? null : t('{value} mm', {'value': focalLength35mm});
    final settings = [
      if (iso != null) t('ISO {value}', {'value': iso}),
      if (fNumber != null) t('f/{value}', {'value': _number(fNumber)}),
      ?_exposure(exposureTime),
      if (focal != null && equivalent != null) t('{focal} ({equivalent})', {'focal': focal, 'equivalent': equivalent})
      else ?(focal ?? equivalent),
    ];
    final coordinates = lat != null && lon != null ? '${_number(lat, 6)}, ${_number(lon, 6)}' : null;

    return SingleChildScrollView(
      padding: const EdgeInsets.fromLTRB(22, 0, 22, 14),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Text(t('Details'), style: context.type.titleMedium),
        const SizedBox(height: 14),
        if (taken != null) _row(context, t('Taken'), Text(_date(context, taken))),
        _row(context, t('Name'), Text(node.name)),
        if (node.size >= 0) _row(context, t('Size'), Text(formatSize(node.size))),
        if (width != null && height != null) _row(context, t('Resolution'), Text(t('{width} × {height} ({megapixels} MP)', {
          'width': width, 'height': height, 'megapixels': _number(width * height / 1000000),
        }))),
        if (camera.isNotEmpty) _row(context, t('Camera'), Text(camera)),
        if (lens != null && lens.isNotEmpty) _row(context, t('Lens'), Text(lens)),
        if (settings.isNotEmpty) Padding(
          padding: const EdgeInsets.only(bottom: 10),
          child: Semantics(
            label: t('Camera settings'),
            child: Wrap(spacing: 12, runSpacing: 4, children: [for (final setting in settings) Text(setting)]),
          ),
        ),
        if (duration != null) _row(context, t('Duration'), Text(formatDuration(Duration(milliseconds: duration)))),
        if (coordinates != null) _row(context, t('Place'), api == null ? Text(coordinates) : TextButton(
          style: TextButton.styleFrom(padding: EdgeInsets.zero, alignment: AlignmentDirectional.centerStart),
          onPressed: () {
            final navigator = Navigator.of(context, rootNavigator: true);
            navigator.pop();
            navigator.push(MaterialPageRoute<void>(builder: (_) => Scaffold(
              appBar: AppBar(title: Text(t('Map'))),
              body: MapScreen(api: api!, embedded: true, focus: (lat: lat!, lon: lon!)),
            )));
          },
          child: Text(coordinates),
        )),
        if (folder != null && folder!.isNotEmpty) _row(context, t('Folder'), Text(folder!)),
        if (details.text case final text? when text.isNotEmpty) ...[
          _row(context, t('Text in the photo'), SelectableText(text, key: const ValueKey('photo-text'))),
          Align(alignment: AlignmentDirectional.centerStart, child: CopyButton(text: text)),
          const SizedBox(height: 10),
        ],
        if (loading) Text(t('Loading details…'), style: context.type.bodySmall),
        if (failed) Text(t('Could not load photo details'), style: context.type.bodySmall),
      ]),
    );
  }
}
