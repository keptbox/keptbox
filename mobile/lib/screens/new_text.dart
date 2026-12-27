import 'dart:async';
import 'dart:convert';

import 'package:flutter/gestures.dart' show DragStartBehavior;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api.dart';
import '../i18n.dart';
import '../text_drafts.dart';
import '../ui/note_markdown.dart';
import '../ui/text_editing.dart';
import '../ui/theme.dart';
import 'shell.dart' show App, guard, say, Notice;

/// Writes a document in the chosen folder, or saves a new version of the file that was opened.
class NewTextScreen extends StatefulWidget {
  const NewTextScreen({super.key, required this.api, required this.parent, this.saved, this.existing, this.initial = '', this.bom = false, this.fromStartup = false});
  final Api api;
  final String parent, initial;
  final Node? existing;
  final VoidCallback? saved;
  final bool bom, fromStartup;

  @override
  State<NewTextScreen> createState() => _NewTextScreenState();
}

class _NewTextScreenState extends State<NewTextScreen> with WidgetsBindingObserver {
  late final initialName = widget.existing?.name ?? t('New document.md');
  late final initialText = widget.initial.replaceAll(RegExp(r'\r\n?'), '\n');
  late final words = NoteController(initialText);
  late String original = widget.initial;
  late bool bom = widget.bom;
  bool legacyStartupDraft = false;
  late String name = initialName;
  late Node? revision = widget.existing;
  late final _key = TextDraft.key(
    identical(App.current?.api, widget.api) ? App.current!.me.rootId : widget.api.base,
    widget.parent, widget.existing,
  );
  final focus = FocusNode();
  final scroll = ScrollController();
  SharedPreferences? prefs;
  bool restoring = true, saving = false, asking = false, preview = false;
  bool restored = false, persistenceFailed = false;
  Timer? _draftTimer, _draftDeadline, _countTimer;
  late var _counts = _count(words.text);
  Future<void>? _persisting;
  bool _draftChanged = false;
  String lastText = '';

  bool get dirty => restored || name != initialName || words.text != initialText;
  String get fileName => name.contains('.') ? name : '$name.md';

  @override
  void initState() {
    super.initState();
    lastText = words.text;
    _counts = _count(lastText);
    words.addListener(_changed);
    WidgetsBinding.instance.addObserver(this);
    WidgetsBinding.instance.addPostFrameCallback((_) => unawaited(_restore()));
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _countTimer?.cancel();
    _flushDraft();
    words.dispose();
    focus.dispose();
    scroll.dispose();
    super.dispose();
  }

  Future<void> _restore() async {
    try {
      prefs = await SharedPreferences.getInstance();
    } on Exception {
      persistenceFailed = true;
    }
    if (!mounted) return;
    final draft = prefs == null ? null : TextDraft.read(prefs!, _key);
    if (draft != null) {
      final restore = await showDialog<bool>(context: context, builder: (c) => AlertDialog(
        title: Text(t('Restore draft?')),
        content: Text(t('Unsaved changes were kept on this device.')),
        actions: [
          TextButton(onPressed: () => Navigator.pop(c), child: Text(t('Cancel'))),
          TextButton(onPressed: () => Navigator.pop(c, false), child: Text(t('Discard draft'))),
          FilledButton(onPressed: () => Navigator.pop(c, true), child: Text(t('Restore draft'))),
        ],
      ));
      if (!mounted) return;
      if (restore == null) {
        Navigator.pop(context);
        return;
      }
      if (restore) {
        restored = widget.fromStartup || draft.node?.rev != widget.existing?.rev;
        if (widget.existing == null) name = draft.name;
        revision = draft.node ?? revision;
        if (restored && draft.bom != null) {
          original = draft.words;
          bom = draft.bom!;
        }
        legacyStartupDraft = widget.fromStartup && draft.node != null && draft.bom == null;
        final text = draft.words.replaceAll(RegExp(r'\r\n?'), '\n');
        words.value = TextEditingValue(text: text, selection: TextSelection.collapsed(offset: text.length));
      } else {
        await _forget();
        if (widget.fromStartup) {
          if (mounted) Navigator.pop(context);
          return;
        }
      }
    }
    if (!mounted) return;
    setState(() => restoring = false);
    focus.requestFocus();
  }

  Future<void> _forget() async {
    _stopDraftTimers();
    _draftChanged = false;
    await _persisting;
    try {
      if (await prefs?.remove(_key) == false) _draftError();
    } on Exception {
      _draftError();
    }
  }

  void _draftError() {
    if (mounted && !persistenceFailed) setState(() => persistenceFailed = true);
  }

  void _keep() {
    if (prefs == null || restoring || saving) return;
    _draftChanged = true;
    _draftTimer?.cancel();
    _draftTimer = Timer(const Duration(milliseconds: 300), _flushDraft);
    // Keep a recent draft even when there is no pause in typing.
    _draftDeadline ??= Timer(const Duration(seconds: 1), _flushDraft);
  }

  void _stopDraftTimers() {
    _draftTimer?.cancel();
    _draftDeadline?.cancel();
    _draftDeadline = null;
  }

  void _flushDraft() {
    _stopDraftTimers();
    final store = prefs;
    if (_draftChanged && store != null) _persisting ??= _writeDraft(store);
  }

  Future<void> _writeDraft(SharedPreferences store) async {
    try {
      _draftChanged = false;
      final kept = dirty
          ? await TextDraft(widget.parent, name, preserveLineEndings(original, words.text), revision,
              DateTime.now().millisecondsSinceEpoch, bom: legacyStartupDraft ? null : bom).keep(store, _key)
          : await store.remove(_key);
      if (!kept) _draftError();
    } on Exception {
      _draftError();
    } finally {
      _persisting = null;
      if (_draftChanged && !(_draftTimer?.isActive ?? false)) _flushDraft();
    }
  }

  static Map<String, int> _count(String text) {
    final content = text.trim();
    return {
      'words': content.isEmpty ? 0 : RegExp(r'\S+').allMatches(content).length,
      'characters': text.characters.length,
    };
  }

  void _changed() {
    if (words.text != lastText) {
      lastText = words.text;
      _keep();
      _countTimer?.cancel();
      _countTimer = Timer(const Duration(milliseconds: 250), () {
        if (mounted) setState(() => _counts = _count(lastText));
      });
      setState(() {});
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.hidden || state == AppLifecycleState.paused ||
        state == AppLifecycleState.detached) {
      _flushDraft();
    }
  }

  Future<void> _rename() async {
    var proposed = name;
    final next = await showDialog<String>(context: context, builder: (c) => AlertDialog(
      title: Text(t('Rename')),
      content: TextFormField(
        initialValue: name, autofocus: true, decoration: InputDecoration(labelText: t('Name')),
        onChanged: (value) => proposed = value,
        onFieldSubmitted: (value) => Navigator.pop(c, value),
      ),
      actions: [
        TextButton(onPressed: () => Navigator.pop(c), child: Text(t('Cancel'))),
        FilledButton(onPressed: () => Navigator.pop(c, proposed), child: Text(t('Save'))),
      ],
    ));
    if (next == null || !mounted) return;
    setState(() {
      name = next.trim().isEmpty ? initialName : next.trim();
      if (!markdownName(fileName)) preview = false;
    });
    _keep();
  }

  Future<void> _save() async {
    if (saving || restoring) return;
    setState(() => saving = true);
    final ok = await guard(context, () async {
      if (legacyStartupDraft) {
        final content = await widget.api.text(revision!);
        original = content.text;
        bom = content.bom;
      }
      final contents = (bom ? '\uFEFF' : '') + preserveLineEndings(original, words.text);
      await widget.api.uploadData(BytesData(utf8.encode(contents)), widget.parent, name: fileName, replacing: revision);
    });
    if (!mounted) return;
    if (!ok) {
      setState(() => saving = false);
      return;
    }
    await _forget();
    if (!mounted) return;
    widget.saved?.call();
    say(context, t('Saved'), kind: Notice.success);
    Navigator.pop(context, true);
  }

  Future<void> _leave() async {
    if (saving || restoring || asking) return;
    if (!dirty) {
      Navigator.pop(context);
      return;
    }
    asking = true;
    final answer = await showDialog<bool>(context: context, builder: (c) => AlertDialog(
      title: Text(t('Save changes?')),
      content: Text(t('This document has unsaved changes.')),
      actions: [
        TextButton(onPressed: () => Navigator.pop(c), child: Text(t('Cancel'))),
        TextButton(onPressed: () => Navigator.pop(c, false), child: Text(t("Don't save"))),
        FilledButton(onPressed: () => Navigator.pop(c, true), child: Text(t('Save'))),
      ],
    ));
    if (!mounted) return;
    if (answer == false) {
      await _forget();
      if (mounted) Navigator.pop(context);
    }
    asking = false;
    if (answer == true) await _save();
  }

  void _edit(VoidCallback run) {
    run();
    focus.requestFocus();
  }

  void _switch(bool value) {
    setState(() => preview = value);
    if (value) {
      focus.unfocus();
    } else {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && !preview) focus.requestFocus();
      });
    }
  }

  Widget _toolbar(bool markdown) {
    final tools = [
      (NoteCommand.bold, LucideIcons.bold, t('Bold')),
      (NoteCommand.italic, LucideIcons.italic, t('Italic')),
      (NoteCommand.strike, LucideIcons.strikethrough, t('Strikethrough')),
      (NoteCommand.h1, LucideIcons.heading1, t('Heading 1')),
      (NoteCommand.h2, LucideIcons.heading2, t('Heading 2')),
      (NoteCommand.h3, LucideIcons.heading3, t('Heading 3')),
      (NoteCommand.bullet, LucideIcons.list, t('Bulleted list')),
      (NoteCommand.number, LucideIcons.listOrdered, t('Numbered list')),
      (NoteCommand.check, LucideIcons.listChecks, t('Checklist')),
      (NoteCommand.quote, LucideIcons.quote, t('Quote')),
      (NoteCommand.code, LucideIcons.code, t('Inline code')),
      (NoteCommand.block, LucideIcons.codeXml, t('Code block')),
      (NoteCommand.link, LucideIcons.link, t('Insert link')),
      (NoteCommand.rule, LucideIcons.minus, t('Horizontal rule')),
      (NoteCommand.indent, LucideIcons.indentIncrease, t('Indent')),
      (NoteCommand.outdent, LucideIcons.indentDecrease, t('Outdent')),
    ];
    return Material(
      color: context.kb.surface,
      child: Scrollbar(
        controller: scroll,
        child: SingleChildScrollView(
          controller: scroll, scrollDirection: Axis.horizontal, padding: const EdgeInsets.symmetric(horizontal: 8),
          child: Row(children: [
            IconButton(tooltip: t('Undo'), icon: const Icon(LucideIcons.undo2), onPressed: saving || !words.canUndo ? null : () => _edit(words.undo)),
            IconButton(tooltip: t('Redo'), icon: const Icon(LucideIcons.redo2), onPressed: saving || !words.canRedo ? null : () => _edit(words.redo)),
            if (markdown) ...[
              SizedBox(height: 24, child: VerticalDivider(color: context.kb.line)),
              for (final (command, icon, label) in tools)
                IconButton(tooltip: label, icon: Icon(icon, size: 19), onPressed: saving ? null : () => _edit(() => words.format(command))),
            ],
          ]),
        ),
      ),
    );
  }

  Widget _withBackGesture(Widget editor) {
    if (Theme.of(context).platform != TargetPlatform.iOS || !dirty || restoring || saving) return editor;
    // Cupertino disables its interactive pop when PopScope blocks it. Use the
    // page edge to ask about the draft while that pop is blocked.
    final direction = Directionality.of(context) == TextDirection.ltr ? 1 : -1;
    var distance = 0.0;
    return Stack(fit: StackFit.expand, children: [
      editor,
      PositionedDirectional(
        start: 0, top: 0, bottom: 0, width: 18,
        child: GestureDetector(
          behavior: HitTestBehavior.translucent,
          dragStartBehavior: DragStartBehavior.down,
          onHorizontalDragStart: (_) => distance = 0,
          onHorizontalDragUpdate: (details) => distance += direction * details.delta.dx,
          onHorizontalDragEnd: (_) {
            if (distance > 48) unawaited(_leave());
          },
        ),
      ),
    ]);
  }

  // Slim, as a bar's button is: the theme's are made for the foot of a page. While it saves the ring stands where the
  // word was, so that nothing beside it moves.
  Widget _saveButton() => FilledButton(
        key: const ValueKey('text-save'),
        onPressed: saving || restoring || (widget.existing != null && !dirty) ? null : _save,
        style: FilledButton.styleFrom(
          minimumSize: const Size(0, 36),
          padding: const EdgeInsets.symmetric(horizontal: 16),
          shape: const StadiumBorder(),
          tapTargetSize: MaterialTapTargetSize.padded,
          visualDensity: VisualDensity.standard,
        ),
        child: Stack(alignment: Alignment.center, children: [
          Visibility.maintain(visible: !saving, child: Text(t('Save'), maxLines: 1)),
          if (saving) SizedBox.square(dimension: 16, child: CircularProgressIndicator(strokeWidth: 2, semanticsLabel: t('Saving…'))),
        ]),
      );

  @override
  Widget build(BuildContext context) {
    final markdown = markdownName(fileName);
    final count = t('{words} words · {characters} characters', _counts);
    return PopScope(
      canPop: !dirty && !saving && !restoring,
      onPopInvokedWithResult: (didPop, _) { if (!didPop) unawaited(_leave()); },
      child: _withBackGesture(Scaffold(
        appBar: AppBar(
          leading: IconButton(tooltip: t('Close'), icon: const Icon(LucideIcons.x), onPressed: saving || restoring ? null : _leave),
          titleSpacing: 0,
          title: widget.existing != null ? Text(name) : TextButton(
            onPressed: saving || restoring ? null : _rename,
            child: Text(fileName, maxLines: 1, overflow: TextOverflow.ellipsis),
          ),
          actions: [
            Padding(padding: const EdgeInsetsDirectional.only(end: 12), child: Center(child: _saveButton())),
          ],
        ),
        body: restoring ? const SizedBox.shrink() : SafeArea(
          top: false,
          child: Column(children: [
            if (markdown)
              Padding(
                padding: const EdgeInsets.all(8),
                child: SegmentedButton<bool>(
                  showSelectedIcon: false,
                  segments: [ButtonSegment(value: false, label: Text(t('Edit'))), ButtonSegment(value: true, label: Text(t('Preview')))],
                  selected: {preview}, onSelectionChanged: (next) => _switch(next.single),
                ),
              ),
            Expanded(
              child: Center(
                child: ConstrainedBox(
                  constraints: const BoxConstraints(maxWidth: 680),
                  child: preview
                      ? SizedBox.expand(child: NoteMarkdown(words.text,
                          padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 12),
                        ))
                      : CallbackShortcuts(
                          bindings: {
                            const SingleActivator(LogicalKeyboardKey.keyZ, control: true): words.undo,
                            const SingleActivator(LogicalKeyboardKey.keyZ, control: true, shift: true): words.redo,
                            const SingleActivator(LogicalKeyboardKey.keyY, control: true): words.redo,
                            const SingleActivator(LogicalKeyboardKey.keyZ, meta: true): words.undo,
                            const SingleActivator(LogicalKeyboardKey.keyZ, meta: true, shift: true): words.redo,
                          },
                          child: TextField(
                            controller: words, focusNode: focus, readOnly: saving,
                            expands: true, maxLines: null, textAlignVertical: TextAlignVertical.top,
                            smartDashesType: SmartDashesType.disabled, smartQuotesType: SmartQuotesType.disabled,
                            keyboardType: TextInputType.multiline, textInputAction: TextInputAction.newline,
                            style: context.type.bodyLarge?.copyWith(height: 1.6),
                            decoration: InputDecoration(
                              hintText: t('Write here'), alignLabelWithHint: true,
                              filled: false, border: InputBorder.none, enabledBorder: InputBorder.none, focusedBorder: InputBorder.none,
                              contentPadding: const EdgeInsets.symmetric(horizontal: 24, vertical: 12),
                            ),
                          ),
                        ),
                ),
              ),
            ),
            Padding(
              padding: const EdgeInsetsDirectional.fromSTEB(12, 3, 12, 5),
              child: Row(mainAxisAlignment: MainAxisAlignment.end, children: [
                if (persistenceFailed) Expanded(child: Text(t('Could not keep the draft on this device.'), style: context.type.bodySmall)),
                Text(count, style: context.type.bodySmall?.copyWith(color: context.kb.muted)),
              ]),
            ),
            if (!preview) _toolbar(markdown),
          ]),
        ),
      )),
    );
  }
}
