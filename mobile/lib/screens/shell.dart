import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:file_picker/file_picker.dart';
import 'package:connectivity_plus/connectivity_plus.dart';
import 'package:flutter/foundation.dart' show ValueListenable, setEquals;
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show RenderProxyBox;
import 'package:flutter/services.dart';
import 'package:image_picker/image_picker.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../alarm.dart' show AlarmWatch;
import '../api.dart';
import '../app_update.dart' show AppUpdate;
import '../arrivals.dart' show ArrivalWatch;
import '../phone_delete.dart' show PhoneWent;
import '../phone_words.dart';
import '../text_drafts.dart';
import '../audio.dart';
import '../backup_log.dart';
import '../camera_backup.dart' show cameraFolder;
import '../connection.dart';
import '../disks.dart';
import '../gallery.dart';
import '../i18n.dart';
import '../locked.dart' show LockedBackup, LockedMoves;
import '../network_wait.dart' show unreachable;
import '../offline.dart';
import '../phone.dart' show realName;
import '../songs.dart';
import '../start_page.dart';
import '../put_where.dart';
import '../share_in.dart' show askSameNames, platform;
import '../shared_place.dart' show SharedPlace;
import '../pool.dart';
import '../backup_monitor.dart';
import '../by_hand.dart';
import '../transfers.dart';
import '../ui/theme.dart';
import '../ui/vinyl.dart';
import '../ui/widgets.dart';
import 'locked.dart' show sayLocked;
import 'folder_picker.dart' show pickFolderAt;
import 'files.dart';
import 'my_files.dart';
import 'new_text.dart';
import 'home.dart';
import 'music.dart' show MusicScreen;
import 'search.dart';
import 'photos.dart';
import 'transfers_screen.dart';
import 'account.dart';
import 'player.dart';
import 'share_targets.dart' show warmShareTargets;
import '../on_screen_timer.dart';
import '../works.dart';
import '../vault.dart' show VaultError;

/// Room left for the floating navigation at the bottom of every list, before the shell has measured it.
const navSpace = 72.0;

/// What the bottom of a page keeps clear (2026-12-06, the owner: "Home: what shows" ended under the bar).
/// In a tab, the shell gives its pages the bar at the bottom as their padding, measured: the navigation, the
/// music when it plays, and the phone's own bar below them. Elsewhere, the phone's own bar alone.
double navRoom(BuildContext context) => MediaQuery.paddingOf(context).bottom;

/// What every screen of a signed-in person works with.
class App {
  App({required this.api, required this.me, required this.connection, required this.signOut}) : folder = ValueNotifier(me.rootId) {
    current = this;
  }

  /// Who is signed in now, for screens opened from anywhere, such as a viewer.
  static App? current;
  final Api api;
  Me me; // as the server said last
  final Connection connection;
  final Future<void> Function() signOut;

  /// The folder open in the Files tab: what the add button adds to.
  final ValueNotifier<String> folder;

  /// A folder someone shared with me, while it is on screen, from whichever tab it was opened: what
  /// is added then goes there, not to my own files.
  String? sharedHere;

  /// Opens a page in the tab that is on the screen, from what lies over all of them; not when the one on top is it
  /// already. None while there are no tabs.
  void Function(WidgetBuilder page, bool Function(Route<dynamic> top) already)? show;

  /// A photo or a film to show in its place among all of them: the Photos tab comes forward and goes to it.
  final photo = ValueNotifier<Node?>(null);
}

/// Shows a short message. It reaches the screen even if the page that asked has gone.
/// [overButton]: the page has a round button at the bottom, which Flutter already puts a notice above;
/// the room kept for the tab bar would then lift it to the middle of the page.
void say(BuildContext context, Object message, {Notice kind = Notice.info, String? action, VoidCallback? onAction, bool long = false, bool overButton = false}) {
  final to = messenger.currentState ?? (context.mounted ? ScaffoldMessenger.maybeOf(context) : null);
  if (to == null) return;
  to.hideCurrentSnackBar();
  final shown = to.showSnackBar(noticeBar(message, kind, action: action, onAction: onAction, long: long, margin: overButton ? const EdgeInsets.fromLTRB(16, 0, 16, 10) : null));
  _notice.value = shown;
  _stands = null;
  if (long && (kind == Notice.error || kind == Notice.warning)) {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (_notice.value == shown) _stands = WidgetsBinding.instance.currentSystemFrameTimeStamp;
    });
  }
  unawaited(shown.closed.whenComplete(() {
    if (_notice.value == shown) _notice.value = null;
  }));
}

/// The message on screen. The bar of transfers lies over every page, and over the message as well: it makes room.
final _notice = ValueNotifier<Object?>(null);

/// Since when a message about what did not work is there, waiting to be read.
Duration? _stands;

/// Once it could be read, it makes room for what begins now: the bar was not seen under the last one's message.
void _makeRoom() {
  final since = _stands, shown = _notice.value;
  if (since == null || shown == null || WidgetsBinding.instance.currentSystemFrameTimeStamp - since < const Duration(seconds: 8)) return;
  _stands = null;
  WidgetsBinding.instance.addPostFrameCallback((_) {
    if (_notice.value == shown) messenger.currentState?.hideCurrentSnackBar();
  });
}

/// Says it went to the trash, with a way back. Lists hear of both. [refused] did not go: how many, and the
/// first one's why, in the same notice, which is then long enough to be read (K1770).
/// It says from where they went, the server or this phone too: "moved to the trash" left one guessing (the owner,
/// 2026-12-24). [phone]: what [afterDelete] answered.
void saidTrashed(BuildContext context, Api api, List<Node> nodes, {List<Refused> refused = const [], PhoneWent? phone}) {
  Transfers.instance.arrived.value++;
  final not = refused.isEmpty
      ? null
      : refused.length == 1
          ? t('1 not moved: {why}', {'why': refused.first.message})
          : t('{n} not moved: {why}', {'n': refused.length, 'why': refused.first.message});
  if (nodes.isEmpty) {
    if (not != null) say(context, not, kind: Notice.error, long: true);
    return;
  }
  // No name: a long one would take two lines, and the person knows what they just moved.
  final n = nodes.length, too = phone?.went ?? 0, left = phone?.left ?? 0;
  final went = [
    if (too == 0) n == 1 ? t('1 item deleted from the server') : t('{n} items deleted from the server', {'n': n})
    else if (too >= n) n == 1 ? t('1 item deleted from the server and this phone') : t('{n} items deleted from the server and this phone', {'n': n})
    else t('{n} items deleted from the server, {m} from this phone', {'n': n, 'm': too}),
    if (left > 0) t('Still on this phone: {n}', {'n': left}),
  ].join('\n');
  say(
    context,
    not == null ? went : '$went\n$not',
    kind: not == null ? Notice.success : Notice.error,
    long: not != null,
    action: t('Undo'),
    onAction: () async {
      // In one request (K1774): thousands one after another took minutes.
      ManyResult? r;
      if (await guard(context, () async => r = await api.restoreMany(nodes))) {
        Transfers.instance.arrived.value++;
        if (r!.refused.isNotEmpty && context.mounted) say(context, notBack(r!.refused), kind: Notice.error, long: true);
      }
    },
  );
}

/// Done for the eye at once, for real when the notice has gone unless Undo was tapped (K1736): for what the
/// server cannot bring back, an album deleted or photos taken out of one. [restore] shows it again.
void deferred(BuildContext context, String message, Future<void> Function() commit, {VoidCallback? restore}) {
  var settled = false;
  late final Timer timer;
  Future<void> run() async {
    if (settled) return;
    settled = true;
    try {
      await commit();
    } on Object catch (e) {
      restore?.call();
      if (context.mounted) say(context, e, kind: Notice.error);
    }
  }

  timer = Timer(const Duration(seconds: 6), run); // as long as the notice stays
  say(context, message, kind: Notice.success, action: t('Undo'), onAction: () {
    if (settled) return;
    settled = true;
    timer.cancel();
    restore?.call();
  });
}

/// Among many, those that did not move: how many, and the first one's why (K1770).
String notMoved(List<Refused> refused) =>
    refused.length == 1 ? t('1 not moved: {why}', {'why': refused.first.message}) : t('{n} not moved: {why}', {'n': refused.length, 'why': refused.first.message});

/// Among many, those that did not come back from the trash, and why (K1774).
String notBack(List<Refused> refused) =>
    refused.length == 1 ? t('1 not brought back: {why}', {'why': refused.first.message}) : t('{n} not brought back: {why}', {'n': refused.length, 'why': refused.first.message});

/// Moves or copies [nodes] into the folder [to] and says how that ended, with the way back (ADR 0104). A long one is
/// seen meanwhile in the bar over the pages and among the jobs, and its end is said wherever one is by then.
Future<void> carry(BuildContext context, Api api, List<Node> nodes, String to, {bool copy = false}) async {
  final at = navigator.currentContext ?? context;
  messenger.currentState?.hideCurrentSnackBar(); // what was said of the last one
  ({ManyResult many, WorkEnd end})? r;
  if (!await guard(at, () async => r = await ServerWorks.instance.run(api, nodes, to, copy: copy)) || !at.mounted) return;
  final many = r!.many, went = many.done.length;
  Transfers.instance.arrived.value++;
  if (r!.end != WorkEnd.done) {
    return say(
      at,
      r!.end == WorkEnd.cut
          ? t('Not finished: the server was started again. What had not gone yet is where it was.')
          : t(copy ? 'Stopped: {n} of {total} copied.' : 'Stopped: {n} of {total} moved. The rest is where it was.', {'n': went, 'total': nodes.length}),
      kind: r!.end == WorkEnd.cut ? Notice.warning : Notice.info,
      long: r!.end == WorkEnd.cut, // the one nobody asked for stays until it is read
    );
  }
  if (!copy) return saidMoved(at, api, [for (final n in nodes) if (many.done.contains(n.id)) n], now: many.nodes, refused: many.refused);
  final not = many.refused.isEmpty ? null : notCopied(many.refused);
  final made = many.nodes.isEmpty && not == null ? nodes.length : many.nodes.length; // an older server says nothing of them
  final said = made == 1 ? t('Copied 1 item') : t('Copied {n} items', {'n': made});
  say(
    at,
    not == null ? said : made == 0 ? not : '$said\n$not',
    kind: not == null ? Notice.success : Notice.error,
    long: not != null,
    action: many.nodes.isEmpty ? null : t('Undo'),
    // To the trash: nothing is lost by undoing.
    onAction: () async {
      if (await guard(at, () => api.trashMany(many.nodes))) Transfers.instance.arrived.value++;
    },
  );
}

/// Says how one ended that was begun on another device, or here before the app was closed and opened again.
void _saidOver(ServerWork w) {
  final at = navigator.currentContext;
  if (at == null || !at.mounted) return;
  if (w.state == 'failed') return say(at, t(w.message), kind: Notice.error, long: true);
  if (w.state != 'done' || w.went == 0) return;
  Transfers.instance.arrived.value++;
  final one = w.went == 1;
  if (w.arrange) return say(at, arrangedText(w.went), kind: Notice.success);
  say(at, w.copy ? (one ? t('Copied 1 item') : t('Copied {n} items', {'n': w.went})) : (one ? t('1 item moved') : t('Moved {n} items', {'n': w.went})), kind: Notice.success);
}

/// Stops one. What went stays where it went, and how many that were is said at its end.
Future<void> stopWork(BuildContext context, ServerWork w) async {
  final app = App.current, at = navigator.currentContext ?? context;
  if (app != null) await guard(at, () => ServerWorks.instance.stop(app.api, w));
}

/// What one of them does, in a few words.
String workName(ServerWork w) {
  final folder = w.parentId == App.current?.me.rootId ? t('My files') : w.folder;
  if (w.arrange) return t('Putting photos in order in “{folder}”', {'folder': folder});
  return w.copy ? t('Copying to “{folder}”', {'folder': folder}) : t('Moving to “{folder}”', {'folder': folder});
}

IconData workIcon(ServerWork w) => w.arrange ? LucideIcons.folderTree : w.copy ? LucideIcons.copy : LucideIcons.folderInput;

/// What was put in order.
String arrangedText(int n) => n == 1 ? t('1 photo is in its new folder') : t('{n} photos are in their new folders', {'n': formatCount(n)});

/// Among many, those that were not copied, and why.
String notCopied(List<Refused> refused) =>
    refused.length == 1 ? t('1 not copied: {why}', {'why': refused.first.message}) : t('{n} not copied: {why}', {'n': refused.length, 'why': refused.first.message});

/// Says it moved, with a way back to where each was. If a name is taken there by now, it says so. [nodes]
/// are those that moved, as they were; [now] as the server has them since, when it said; [refused] did not.
void saidMoved(BuildContext context, Api api, List<Node> nodes, {List<Node> now = const [], List<Refused> refused = const []}) {
  final current = {for (final n in now) n.was ?? n.id: n};
  final back = <String, List<String>>{}; // the folder each was in → those
  for (final n in nodes) {
    if (n.parentId != null) back.putIfAbsent(n.parentId!, () => []).add(n.id);
  }
  final not = refused.isEmpty ? null : notMoved(refused);
  if (nodes.isEmpty) {
    if (not != null) say(context, not, kind: Notice.error, long: true);
    return;
  }
  final went = nodes.length == 1 ? t('1 item moved') : t('Moved {n} items', {'n': nodes.length});
  say(
    context,
    not == null ? went : '$went\n$not',
    kind: not == null ? Notice.success : Notice.error,
    long: not != null,
    action: back.isEmpty ? null : t('Undo'),
    onAction: back.isEmpty
        ? null
        : () async {
            if (await guard(context, () async {
              for (final e in back.entries) {
                // Each at its revision since the move: the server's answer, or asked again.
                final those = [for (final id in e.value) current[id] ?? await api.node(id)];
                await ServerWorks.instance.run(api, those, e.key);
              }
            })) {
              Transfers.instance.arrived.value++;
            }
          },
  );
}

/// Whether it worked, at a glance: what a word on a black bar does not say.
enum Notice { success, info, warning, error }

SnackBar noticeBar(Object message, Notice kind, {String? action, VoidCallback? onAction, bool long = false, EdgeInsets? margin}) => SnackBar(
      margin: margin,
      // With an action it would stay until pressed, over whatever comes next.
      persist: false,
      // [long]: what is said while something slow goes on, taken away when it is done.
      duration: long ? const Duration(minutes: 10) : Duration(seconds: kind == Notice.error ? 8 : 6),
      backgroundColor: Colors.transparent,
      elevation: 0,
      padding: EdgeInsets.zero,
      // The coloured box draws its own edge; the bar's own one stayed behind when the box was swiped
      // away (K708). The bar itself goes sideways now, frame and all.
      shape: const RoundedRectangleBorder(borderRadius: BorderRadius.all(Radius.circular(12))),
      dismissDirection: DismissDirection.horizontal,
      // The action inside the bar, at its right: as Flutter's own it sat beside it, a second box.
      content: _NoticeContent('$message', kind, action: action, onAction: onAction),
    );

class _NoticeContent extends StatelessWidget {
  const _NoticeContent(this.message, this.kind, {this.action, this.onAction});
  final String message;
  final Notice kind;
  final String? action;
  final VoidCallback? onAction;

  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    final (icon, color) = switch (kind) {
      Notice.success => (LucideIcons.circleCheck, kb.success),
      Notice.info => (LucideIcons.info, kb.accent),
      Notice.warning => (LucideIcons.triangleAlert, kb.warning),
      Notice.error => (LucideIcons.circleAlert, kb.danger),
    };
    // Good news is a full green, readable on any page under it; the rest a tint of its colour.
    final solid = kind == Notice.success;
    final fill = solid ? kb.successSolid : Color.alphaBlend(color.withValues(alpha: .16), kb.surface);
    final ink = solid ? Colors.white : kb.text;
    return Container(
      padding: EdgeInsetsDirectional.fromSTEB(14, action == null ? 12 : 4, action == null ? 14 : 4, action == null ? 12 : 4),
      decoration: BoxDecoration(
        color: fill,
        borderRadius: BorderRadius.circular(12),
        border: solid ? null : Border.all(color: color.withValues(alpha: .45)),
        boxShadow: const [BoxShadow(color: Color(0x33000000), blurRadius: 12, offset: Offset(0, 4))],
      ),
      child: Row(children: [
        Icon(icon, size: 19, color: solid ? Colors.white : color),
        const SizedBox(width: 10),
        Expanded(child: Text(message, maxLines: 8, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium?.copyWith(color: ink, fontWeight: solid ? FontWeight.w500 : null))),
        if (action case final label?)
          TextButton(
            style: TextButton.styleFrom(foregroundColor: solid ? Colors.white : color, textStyle: context.type.labelLarge?.copyWith(fontWeight: FontWeight.w700)),
            onPressed: () {
              messenger.currentState?.hideCurrentSnackBar();
              onAction?.call();
            },
            child: Text(label),
          ),
      ]),
    );
  }
}

/// Asks where, then downloads in the background and puts it there.
Future<void> saveFileAs(BuildContext context, Api api, Node n) async {
  var done = false;
  if (n.isDir) {
    final picked = await Transfers.instance.pickFolderToSave();
    if (picked == null || !context.mounted) return;
    say(context, t('Saving in the background. It is in Transfers.'), kind: Notice.info);
    int? saved;
    await guard(context, () async => saved = await Transfers.instance.saveInto(api, [n], picked));
    if (saved != null && context.mounted) say(context, t('{n} saved', {'n': saved!}), kind: Notice.success);
    return;
  }
  await guard(context, () async => done = await Transfers.instance.saveAs(api, n, started: () {
        if (context.mounted) say(context, t('Saving in the background. It is in Transfers.'), kind: Notice.info);
      }));
  if (done && context.mounted) say(context, t('Saved'), kind: Notice.success);
}

/// Runs something and says what went wrong in words, if it does.
Future<bool> guard(BuildContext context, Future<void> Function() work) async {
  try {
    await work();
    return true;
  } on Cancelled {
    return false;
  } on ApiError catch (e) {
    unawaited(BackupLog.error('a request', '${e.status} ${e.code} ${e.message}'));
    if (context.mounted) say(context, e.message, kind: Notice.error);
  } on VaultError catch (e) {
    if (context.mounted) say(context, e.message, kind: Notice.error);
  } on FileSystemException catch (e, stack) {
    unawaited(BackupLog.error('a file on the phone', e, stack));
    if (context.mounted) say(context, t('Something went wrong'), kind: Notice.error);
  } on PlatformException catch (e, stack) {
    unawaited(BackupLog.error('Android', e, stack));
    if (context.mounted) say(context, t('Something went wrong'), kind: Notice.error);
  }
  return false;
}

/// Says what went up, for small files that are gone before anything else could say so.
void _uploaded(BuildContext context, bool done, int count) {
  if (done && count > 0 && context.mounted) say(context, count == 1 ? t('Uploaded') : t('{n} uploaded', {'n': count}), kind: Notice.success);
}

/// Picks files from the phone and uploads them.
Future<void> uploadInto(BuildContext context, Api api, String folder) async {
  final messages = ScaffoldMessenger.maybeOf(context);
  final picked = await FilePicker.pickFiles(onFileLoading: (status) {
    if (status == FilePickerStatus.picking && context.mounted) say(context, t('Preparing the file…'), kind: Notice.info); // a big one is copied first
  });
  messages?.hideCurrentSnackBar(); // it is prepared: what comes now says itself
  if (!context.mounted) return;
  final width = await uploadWidth();
  if (!context.mounted) return;
  final files = picked.where((f) => f.path != null).toList();
  final replace = await askSameNames(context, api, folder, [for (final f in files) f.name]);
  if (replace == null || !context.mounted) return;
  final went = await guard(context, () async => Transfers.instance.uploadAll(api, [
        for (final f in files) ?await HandFile.of(File(f.path!), folder, f.name, replace: replace.contains(f.name)),
      ], width));
  if (context.mounted) _uploaded(context, went, files.length);
}

/// Picks photos and videos in the phone's own gallery view, where they can be recognised. What the
/// picker hands over are copies, so they go when they have been sent.
///
/// For an [album] they go to the Camera folder of one's own, and from there into it: an album holds what its people have.
Future<void> uploadMedia(BuildContext context, Api api, String folder, {String? album}) async {
  // Android copies every one chosen before handing them over, which takes a while for thousands: said
  // from the start, under the picker, so the screen it leaves for is not silent.
  final messages = ScaffoldMessenger.maybeOf(context);
  say(context, t('Getting the photos ready…'), kind: Notice.info, long: true);
  final picked = await ImagePicker().pickMultipleMedia();
  messages?.hideCurrentSnackBar();
  if (picked.isEmpty || !context.mounted) return;
  if (picked.length > 20) say(context, t('{n} files on their way. Transfers shows how far.', {'n': picked.length}), kind: Notice.info);
  final width = await uploadWidth();
  if (!context.mounted) return;
  // Asked for a handful, where a photo picked twice is likely a slip; thousands start at once, and one
  // of a name that is there goes beside it as before.
  var replace = <String>{};
  if (picked.length <= 200 && album == null) {
    final names = [for (final f in picked) await realName(f.name)];
    if (!context.mounted) return;
    final asked = await askSameNames(context, api, folder, names);
    if (asked == null || !context.mounted) return;
    replace = asked;
  }
  final went = await guard(context, () async {
    final files = <HandFile>[];
    for (final f in picked) {
      final name = await realName(f.name);
      if (await HandFile.of(File(f.path), folder, name, removeAfter: true, replace: replace.contains(name), album: album) case final file?) files.add(file);
    }
    await Transfers.instance.uploadAll(api, files, width);
  });
  if (context.mounted) _uploaded(context, went, picked.length);
}

/// Takes a photo or a video with the phone's camera. It goes into the folder open in Files, as an
/// upload from there would; from anywhere else, to the Camera folder.
/// [to]: somewhere else chosen for it, a shared folder or an album.
///
/// The phone's gallery gets it at the same moment, as from the phone's own camera, whatever becomes of the upload: one on
/// the server and one here (the owner, 2026-12-25). What is taken in the vault stays out of it.
///
/// With the server out of reach the gallery has it, and it goes by itself as a photo chosen there does, also with the app
/// closed.
Future<void> capture(BuildContext context, App app, {bool video = false, String? into, PutWhere? to}) async {
  final picker = ImagePicker(), prefs = await SharedPreferences.getInstance();
  // The vault says nothing here, and what it takes must not come into the gallery.
  await prefs.setString(_takingKey, jsonEncode({'video': video, 'into': ?into, if (to != null) 'to': {'id': to.id, 'name': to.name, 'album': to.album}}));
  final XFile? shot;
  try {
    shot = await (video ? picker.pickVideo(source: ImageSource.camera) : picker.pickImage(source: ImageSource.camera));
  } finally {
    await prefs.remove(_takingKey);
  }
  if (shot == null || !context.mounted) return;
  await _taken(context, app, File(shot.path), video: video, into: into, to: to);
}

const _takingKey = 'camera-taking'; // what is being taken, and where it goes

/// Android ends an app out of sight when the camera needs the memory. What was taken meanwhile it hands over once the
/// app is back, and that goes where it was to go.
Future<void> leftByCamera(BuildContext context, App app) async {
  final prefs = await SharedPreferences.getInstance(), was = prefs.getString(_takingKey);
  if (was == null) return;
  await prefs.remove(_takingKey);
  final Map<String, dynamic> j = jsonDecode(was);
  final LostDataResponse left;
  try {
    left = await ImagePicker().retrieveLostData();
  } on UnimplementedError {
    return; // the iPhone's camera is in the app itself, and ends with it
  }
  if (left.file == null || !context.mounted) return;
  final to = j['to'];
  await _taken(context, app, File(left.file!.path), video: j['video'] == true, into: j['into'], to: to == null ? null : PutWhere(to['id'], to['name'], album: to['album'] == true));
}

Future<void> _taken(BuildContext context, App app, File file, {required bool video, String? into, PutWhere? to}) async {
  final name = shotName(file.path, video: video);
  // It may be so all evening: said now, not when it has gone.
  void waits() {
    if (context.mounted) say(context, t('It is on this phone, and goes to KeptBox once your server is reached'), kind: Notice.info);
  }

  void saved() {
    if (context.mounted) say(context, to != null ? t('Saved to {name}', {'name': to.name}) : into == null ? t('Saved to the Camera folder') : t('Saved here'), kind: Notice.success);
  }

  // The backup finds it in the gallery, and must not send it a second time.
  final left = await ByHand.instance.soon(file, () async {
    final gallery = _keep(file, name, video: video);
    String? left; // in the gallery alone: not even its folder could be asked for
    if (!context.mounted) return left;
    final done = await guard(context, () async {
      final String folder;
      try {
        folder = to != null && !to.album ? to.id : into ?? await cameraOf(app);
      } on Exception catch (e) {
        if (!unreachable(e) || (left = await gallery) == null) rethrow;
        return;
      }
      await Transfers.instance.upload(app.api, file, folder, name: name, removeAfter: true, album: to != null && to.album ? to.id : null, gallery: gallery, waits: () async {
        if (await gallery != null) waits();
      });
    });
    if (left != null) return left;
    final kept = await gallery != null;
    if (!context.mounted || kept && !done) return null;
    if (kept) {
      saved();
    } else {
      say(context, t('It could not be put into this phone\'s gallery'), kind: Notice.error);
    }
    return null;
  });
  if (left == null) return;
  waits();
  if (await file.exists()) await file.delete();
  final root = app.me.rootId, sum = Transfers.instance.sum, camera = [for (final a in await handPhone().albums()) if (a.isCamera) (asset: left, album: a.id)];
  final why = to != null ? (await phoneToAlbum(app.api, root, to.id, camera, sum: sum)).why : await sendByHand(app.api, root, camera, sum: sum);
  if (why == null) return saved();
  if (context.mounted) say(context, why, kind: Notice.error);
}

// Null when the gallery did not take it: that never stands in the way of the upload.
Future<String?> _keep(File file, String name, {required bool video}) async {
  try {
    return await putInGallery(file, name: name, video: video, mtime: DateTime.now().millisecondsSinceEpoch, path: 'DCIM/Camera');
  } on Object catch (e, stack) {
    unawaited(BackupLog.error('the gallery', e, stack));
    return null;
  }
}

/// The Camera folder among one's own files, made if missing.
Future<String> cameraOf(App app) async => (await app.api.mkdir(app.me.rootId, cameraFolder, existOk: true)).id;

/// The optional lock on the whole app: the phone's fingerprint or PIN, when the app opens and after
/// a while away. It keeps a borrowed phone out; what is in the vault has its own key.
///
/// It stands above the navigator, so nothing opens over it: a tap on a notification, a shortcut, a file sent
/// from another app. Those wait for [passed], so that nothing they open plays or is read behind it either.
/// The app underneath goes on as it was.
class AppLock extends StatefulWidget {
  const AppLock({super.key, required this.child});
  final Widget child;

  /// How long the app may be away with no question. Tests make it short.
  static Duration grace = const Duration(minutes: 1);

  /// Whether the person is in: yes, too, where there is no lock at all.
  static final unlocked = ValueNotifier(true);

  /// Done once the person is in.
  static Future<void> passed() {
    if (unlocked.value) return Future.value();
    final done = Completer<void>();
    void look() {
      if (!unlocked.value) return;
      unlocked.removeListener(look);
      done.complete();
    }

    unlocked.addListener(look);
    return done.future;
  }

  /// Whether the list of recent apps may show what is on the screen. Android 13 and later can leave that out
  /// alone; before it, only together with every screenshot, which a lock does not take away.
  static Future<void> hideInRecents(bool hide) async {
    try {
      await platform.invokeMethod<void>('hideInRecents', hide);
    } on PlatformException {
      // It shows there, then.
    } on MissingPluginException {
      // Not on a phone.
    }
  }

  @override
  State<AppLock> createState() => _AppLockState();
}

class _AppLockState extends State<AppLock> with WidgetsBindingObserver {
  bool open = false, asking = false;
  bool known = false; // whether there is a lock at all has been read
  bool on = false; // and there is
  bool checking = false;
  bool late = false; // to be asked once the app is on screen: before that Android shows no question
  DateTime? left;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _check();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    AppLock.unlocked.value = true;
    super.dispose();
  }

  void _tell() => AppLock.unlocked.value = open && !checking && !late && left == null;

  Future<void> _check() async {
    checking = true;
    _tell();
    try {
      await _ask();
    } finally {
      checking = false;
      if (mounted) _tell();
    }
  }

  Future<void> _ask() async {
    on = (await SharedPreferences.getInstance()).getBool('app-lock') ?? false;
    if (!mounted) return;
    unawaited(AppLock.hideInRecents(on));
    setState(() {
      known = true;
      open = !on;
    });
    if (!on || asking) return;
    final now = WidgetsBinding.instance.lifecycleState;
    if (now != null && now != AppLifecycleState.resumed) {
      late = true;
      return;
    }
    setState(() => asking = true);
    bool? passed;
    try {
      passed = await platform.invokeMethod<bool>('askIdentity', {'title': 'KeptBox', 'subtitle': phoneWords.askLock, 'cancel': t('Cancel')});
    } on PlatformException {
      passed = false;
    } on MissingPluginException {
      passed = true;
    }
    if (!mounted) return;
    setState(() {
      asking = false;
      open = passed ?? false;
    });
    late = passed == null; // it could not be asked: once the app is back, then
    // What went on while it asked was not heard: passed, and gone before the answer came, is away too.
    final then = WidgetsBinding.instance.lifecycleState;
    if (then != null && then != AppLifecycleState.resumed) left ??= DateTime.now();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (asking) return; // the question itself puts the app in the background
    if (state != AppLifecycleState.resumed) {
      // Not only in the background: with a film in its small window the app is never quite there.
      left ??= DateTime.now();
      // Closed, though the app lives on for a transfer: opened again it asks at once.
      if (state == AppLifecycleState.detached) left = DateTime(0);
      _tell();
      return;
    }
    final away = left == null ? Duration.zero : DateTime.now().difference(left!);
    left = null;
    if (late || (open && away > AppLock.grace)) {
      late = false;
      if (on && open) setState(() => open = false); // at once: not a moment of what was open
      _check();
    }
    _tell();
  }

  // Always the same tree, so that locking never ends what is open underneath.
  @override
  Widget build(BuildContext context) => Stack(children: [
        Positioned.fill(child: ExcludeFocus(excluding: !open, child: Offstage(offstage: !open, child: widget.child))),
        if (!open)
          Positioned.fill(
            child: Material(
              color: Theme.of(context).scaffoldBackgroundColor,
              child: !known
                  ? const SizedBox()
                  : Center(
                      child: Column(mainAxisSize: MainAxisSize.min, children: [
                        const Logo(size: 56),
                        const SizedBox(height: 20),
                        TextButton(onPressed: asking ? null : _check, child: Text(t('Unlock'))),
                      ]),
                    ),
            ),
          ),
      ]);
}

class Shell extends StatefulWidget {
  const Shell({super.key, required this.app});
  final App app;

  /// Begins with one thing: upload, search or text. Null while nobody is signed in.
  static void Function(String what)? ask;
  @override
  State<Shell> createState() => _ShellState();
}

class _ShellState extends State<Shell> with WidgetsBindingObserver {
  final _from = startPage.value; // the page it opens with: another one chosen meanwhile is for the next time
  late int tab = _from.tab;
  // Home, Files, Photos, Settings.
  final navigators = List.generate(4, (_) => GlobalKey<NavigatorState>());
  late final seen = <int>{tab}; // a tab is built when first opened
  final _homeUnder = _Covered(); // a page of its tab lies over Home
  final dock = ValueNotifier(0.0); // how tall the bar at the bottom is, measured; 0 until it is

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _listen(widget.app);
    _lineChanged();
    Shell.ask = _asked;
    unawaited(platform.invokeMethod('launcherActions', {'upload': t('Upload'), 'search': t('Search'), 'text': t('New text document')}).catchError((_) => null));
    unawaited(warmShareTargets()); // the apps to share a photo with, before the first Share (2026-12-20)
    WidgetsBinding.instance.addPostFrameCallback((_) {
      unawaited(_restoreText());
      if (mounted) unawaited(leftByCamera(context, widget.app));
    });
    ServerWorks.instance.over = _saidOver;
    unawaited(_watchNetworks());
  }

  Future<void> _restoreText() async {
    try {
      final app = widget.app;
      final draft = await TextDraft.latest(app.me.rootId);
      if (draft == null) return;
      await AppLock.passed();
      if (!mounted || ModalRoute.of(context)?.isCurrent != true) return;
      await Navigator.of(context, rootNavigator: true).push(MaterialPageRoute<bool>(
        builder: (_) => NewTextScreen(api: app.api, parent: draft.parent, existing: draft.node,
          fromStartup: true, saved: () => Transfers.instance.arrived.value++),
      ));
    } on Exception {
      // A draft can still be offered when the editor is next opened.
    }
  }

  // What Home asks for as it is built, when another page is the first: its place in the bar shows that there is something.
  bool _askedForHome = false;
  void _askForHome() {
    if (seen.contains(0)) return;
    final api = widget.app.api;
    unawaited(AlarmWatch.instance.look(api));
    unawaited(ArrivalWatch.instance.look(api));
    if (!_askedForHome) unawaited(AppUpdate.instance.check(api).catchError((_) => false));
    _askedForHome = true;
  }

  // Another network under the same app: asked at once whether the server is there, not when the app is next opened. Android tells
  // it by itself of Tailscale; this is any change, on every phone.
  StreamSubscription<List<ConnectivityResult>>? _networks;
  Future<void> _watchNetworks() async {
    try {
      var was = {...await Connectivity().checkConnectivity()};
      if (!mounted) return;
      _networks = Connectivity().onConnectivityChanged.listen((kinds) {
        final now = {...kinds};
        final other = !setEquals(now, was) && kinds.any((k) => k != ConnectivityResult.none);
        was = now;
        if (other && WidgetsBinding.instance.lifecycleState == AppLifecycleState.resumed) unawaited(widget.app.connection.newLine());
      }, onError: (_) {});
    } on Object {
      // Not told on this phone, or no phone at all: it is asked when the app is opened, and now and then.
    }
  }

  Timer? _asking;
  // Away only a moment ago: often it is there again in a few seconds, as when one leaves the house.
  void _askNowAndThen() {
    _asking = OnScreenTimer.periodic(const Duration(seconds: 3), (t) {
      if (t.tick >= 20) {
        t.cancel();
        _asking = OnScreenTimer.periodic(const Duration(seconds: 15), (_) => widget.app.connection.apply(), away: const Duration(minutes: 5)); // a transfer may wait for it
      }
      unawaited(widget.app.connection.apply());
    }, away: const Duration(minutes: 5));
  }

  late int _ways = widget.app.connection.ways;
  bool _wasAway = false;
  DateTime? _left; // when the app went from the screen
  bool _begun = false;

  // With the server away it keeps asking, and everything on screen loads again the moment it answers.
  void _lineChanged() {
    final c = widget.app.connection;
    if (c.connecting) {
      _wasAway = true; // what is on screen loads again when it is there
      return;
    }
    if (!_begun) {
      _begun = true;
      _keepUp();
      Disks.instance.load(widget.app.api); // known before Home asks, so that it shows one look, not two (ADR 0044)
    }
    if (c.unreachable) {
      // Home says it (K1401), and nothing else does (the owner, 2026-12-24): the app goes on with what is on the phone.
      _wasAway = true;
      if (_asking == null) {
        _askNowAndThen();
        unawaited(c.apply()); // once more at once, with more time to answer
      }
      return;
    }
    _asking?.cancel();
    _asking = null;
    final another = c.ways != _ways; // reached another way: what was asked before may have got lost, also if nobody saw it break
    _ways = c.ways;
    if (another) picturesAgain();
    if (_wasAway || another || !_askedForHome) _askForHome();
    if (_wasAway || another) {
      _wasAway = false;
      Transfers.instance.arrived.value++;
      BackupMonitor.instance.reached(); // a backup that waited for the server
    }
  }

  @override
  void dispose() {
    _asking?.cancel();
    unawaited(_networks?.cancel());
    if (Shell.ask == _asked) Shell.ask = null;
    _leaveOff(widget.app);
    WidgetsBinding.instance.removeObserver(this);
    dock.dispose();
    super.dispose();
  }

  void _listen(App app) {
    app.connection.addListener(_lineChanged);
    app.photo.addListener(_toPhoto);
    app.show = _show;
  }

  void _leaveOff(App app) {
    app.connection.removeListener(_lineChanged);
    app.photo.removeListener(_toPhoto);
    if (app.show == _show) app.show = null;
  }

  @override
  void didUpdateWidget(Shell old) {
    super.didUpdateWidget(old);
    if (identical(old.app, widget.app)) return;
    _leaveOff(old.app);
    _asking?.cancel(); // it asks the way there was before
    _asking = null;
    _ways = widget.app.connection.ways;
    _listen(widget.app);
    _lineChanged();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state != AppLifecycleState.resumed) {
      _left ??= DateTime.now();
      return;
    }
    // Left with back, Android ends the activity while the app lives on (the player keeps it). The one it comes back in does not
    // know yet that back is ours, and the first press closed the app from any tab.
    unawaited(SystemNavigator.setFrameworkHandlesBack(true));
    widget.app.connection.cameBack(_left == null ? Duration.zero : DateTime.now().difference(_left!));
    _left = null;
    _keepUp();
  }

  // What is kept offline comes on Wi-Fi only: a kept folder can be big.
  Future<void> _keepUp() async {
    LockedMoves.said = sayLocked;
    final me = widget.app.me;
    unawaited(ServerWorks.instance.look(widget.app.api)); // one that went on while the app was closed
    unawaited(LockedMoves.instance.goOn(widget.app.api, me.rootId, me.username));
    unawaited(LockedBackup.instance.goOn(widget.app.api, me.rootId, me.username));
    // Back up now pressed, all or a folder's own, and the app left before its run began: it begins now, with
    // what was asked, which the run reads back (K1601, K1701). One cut off in the middle goes on too.
    BackupMonitor.instance.reaches = widget.app.connection.answers;
    unawaited(Transfers.instance.goOn(widget.app.api));
    unawaited(goOnByHand(widget.app.api, me.rootId));
    unawaited(BackupMonitor.instance.goOn(widget.app.api, widget.app.me.rootId));
    if ((await Connectivity().checkConnectivity()).contains(ConnectivityResult.wifi)) await Offline.instance.sync(widget.app.api, auto: true);
  }

  void _go(int i) {
    HapticFeedback.selectionClick();
    if (i == tab) {
      final pages = navigators[i].currentState;
      if (pages == null) return;
      pages.canPop() ? pages.popUntil((r) => r.isFirst) : _toTop(pages.context);
      return;
    }
    setState(() {
      tab = i;
      seen.add(i);
    });
    Transfers.instance.arrived.value++; // what is shown is fresh when it comes into view
  }

  // The tab's own button, on its first page: back to the top. Far down it jumps most of the way, or thousands of
  // photos would be drawn on the way there.
  void _toTop(BuildContext page) {
    final width = MediaQuery.sizeOf(context).width;
    void look(Element e) {
      if (e.widget case Offstage(offstage: true)) return;
      if (e case StatefulElement(state: final ScrollableState s) when axisDirectionToAxis(s.axisDirection) == Axis.vertical) {
        final at = s.position, box = e.renderObject;
        if (!at.hasContentDimensions || at.pixels <= at.minScrollExtent || box is! RenderBox || !box.hasSize) return;
        final left = box.localToGlobal(Offset.zero).dx;
        if (left < -1 || left >= width - 1) return; // a page beside this one keeps its place
        final near = at.minScrollExtent + at.viewportDimension * 2;
        if (at.pixels > near) at.jumpTo(near);
        unawaited(at.animateTo(at.minScrollExtent, duration: const Duration(milliseconds: 250), curve: Curves.easeOut));
        return;
      }
      e.visitChildren(look);
    }

    (page as Element).visitChildren(look);
  }

  // Show in Photos, from wherever its sheet was open.
  void _toPhoto() {
    if (widget.app.photo.value == null || !mounted) return;
    Navigator.of(context, rootNavigator: true).popUntil((r) => r.isFirst);
    navigators[2].currentState?.popUntil((r) => r.isFirst);
    if (tab != 2) _go(2);
  }

  void _show(WidgetBuilder page, bool Function(Route<dynamic> top) already) {
    if (!mounted) return;
    // Over a page that hides the tabs, such as an album someone sent a link to, it opens there: back leads to it.
    final root = Navigator.of(context, rootNavigator: true);
    Route<dynamic>? top;
    bool look(Route<dynamic> r) => (top = r) is! PopupRoute;
    root.popUntil(look);
    final to = top?.isFirst ?? true ? navigators[tab].currentState : root;
    if (to != root) to?.popUntil(look);
    if (to == null || top != null && already(top!)) return;
    unawaited(to.push(MaterialPageRoute<void>(builder: page)));
  }

  // From a long press on the app's icon: what the plus and Home's search do.
  void _asked(String what) {
    switch (what) {
      case 'home':
        navigators[0].currentState?.popUntil((r) => r.isFirst); // Home itself, not a page opened over it
        if (tab != 0) _go(0);
      case 'search':
        openSearch(context, widget.app);
      case 'text':
        _newText(widget.app.me.rootId);
      case 'upload':
        _add();
    }
  }

  Future<void> _newText(String into) => Navigator.of(context, rootNavigator: true).push(MaterialPageRoute(builder: (_) => NewTextScreen(api: widget.app.api, parent: into, saved: () => Transfers.instance.arrived.value++)));

  Future<void> _add() {
    final app = widget.app, target = app.sharedHere ?? (tab == 1 ? app.folder.value : app.me.rootId);
    return showPanel(context, (c) => AddPanel(app: app, target: target, here: tab == 1 || app.sharedHere != null, outside: context, text: _newText));
  }

  Future<void> _back() async {
    if (await navigators[tab].currentState?.maybePop() ?? false) return;
    if (tab != _from.tab) {
      setState(() => seen.add(tab = _from.tab));
    } else {
      await SystemNavigator.pop();
    }
  }

  Widget _page(int i) => switch (i) {
        0 => HomeScreen(app: widget.app, openTab: _go),
        1 => MyFilesTab(app: widget.app), // with disks, their tabs (ADR 0044)
        2 => PhotosScreen(app: widget.app, first: _from.tab == 2 ? _from.name : 'all'),
        _ => AccountScreen(app: widget.app),
      };

  @override
  Widget build(BuildContext context) => PopScope(
        // Always here first: a page of a tab may have a selection to end, and a tab goes back to
        // Home. NavigatorPopHandler steps aside when the tab has no page to pop, and back then
        // left the app from any tab.
        canPop: false,
        onPopInvokedWithResult: (popped, _) => popped ? null : _back(),
        child: Scaffold(
          extendBody: true,
          body: Stack(children: [
            // The tabs' pages keep clear of the bar at the bottom: told it as their padding (see navRoom).
            Positioned.fill(
              child: ValueListenableBuilder(
                valueListenable: dock,
                builder: (context, tall, tabs) {
                  final mq = MediaQuery.of(context), bottom = tall > 0 ? tall : mq.padding.bottom + navSpace;
                  return MediaQuery(data: mq.copyWith(padding: mq.padding.copyWith(bottom: bottom), viewPadding: mq.viewPadding.copyWith(bottom: max(mq.viewPadding.bottom, bottom))), child: tabs!);
                },
                child: Stack(children: [
                  for (var i = 0; i < navigators.length; i++)
                    Offstage(
                      offstage: tab != i,
                      child: TickerMode(
                        enabled: tab == i,
                        child: seen.contains(i)
                            ? Navigator(
                                key: navigators[i],
                                observers: [PopupWatch(), if (i == 0) _homeUnder],
                                onGenerateRoute: (s) => MaterialPageRoute(settings: s, builder: (_) => _page(i)),
                                onGenerateInitialRoutes: (_, _) => [
                                  MaterialPageRoute<void>(builder: (_) => _page(i)),
                                  if (i == 0 && _from == StartPage.music) MaterialPageRoute<void>(builder: (_) => MusicScreen(app: widget.app)),
                                ],
                              )
                            : const SizedBox(),
                      ),
                    ),
                ]),
              ),
            ),
            Positioned(left: 0, right: 0, bottom: 0, child: Measured(onHeight: (h) => dock.value = h, child: _Dock(key: const ValueKey('dock'), tab: tab, homeUnder: _homeUnder.now, onTab: _go, onAdd: _add))),
          ]),
        ),
      );
}

/// Whether a page lies over the first one of a tab. Said after the frame: the first pages come while the tab is being built.
class _Covered extends NavigatorObserver {
  final now = ValueNotifier(false);
  void _look() => WidgetsBinding.instance.addPostFrameCallback((_) => now.value = this.navigator?.canPop() ?? false);
  @override
  void didPush(Route<dynamic> route, Route<dynamic>? previous) => _look();
  @override
  void didPop(Route<dynamic> route, Route<dynamic>? previous) => _look();
  @override
  void didRemove(Route<dynamic> route, Route<dynamic>? previous) => _look();
}

/// Says how tall its child is laid out, after each change.
class Measured extends SingleChildRenderObjectWidget {
  const Measured({super.key, required this.onHeight, super.child});
  final ValueChanged<double> onHeight;
  @override
  RenderObject createRenderObject(BuildContext context) => _MeasuredBox(onHeight);
  @override
  void updateRenderObject(BuildContext context, RenderObject renderObject) => (renderObject as _MeasuredBox).onHeight = onHeight;
}

class _MeasuredBox extends RenderProxyBox {
  _MeasuredBox(this.onHeight);
  ValueChanged<double> onHeight;
  double? _told;
  @override
  void performLayout() {
    super.performLayout();
    final h = size.height;
    if (h == _told) return;
    _told = h;
    WidgetsBinding.instance.addPostFrameCallback((_) => onHeight(h));
  }
}

/// The bottom of the screen: what is on its way, the music, and the navigation.
class _Dock extends StatelessWidget {
  const _Dock({super.key, required this.tab, required this.homeUnder, required this.onTab, required this.onAdd});
  final int tab;
  final ValueListenable<bool> homeUnder;
  final void Function(int) onTab;
  final VoidCallback onAdd;

  @override
  Widget build(BuildContext context) => Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        ListenableBuilder(listenable: Music.instance, builder: (_, _) => Music.instance.shown == null ? const SizedBox() : MiniPlayer(key: ValueKey(Music.instance.playing))),
        ListenableBuilder(
          listenable: Listenable.merge([AlarmWatch.instance, ArrivalWatch.instance, homeUnder]),
          builder: (_, _) => _Nav(tab: tab, waits: tab == 0 && !homeUnder.value ? null : AlarmWatch.instance.now?.title ?? ArrivalWatch.instance.now?.title, onTab: onTab, onAdd: onAdd),
        ),
      ]);
}

/// Where the song is, how far that is as a line, and how long it runs: all on one line, in the theme's colour (the owner,
/// 2026-12-24: over one another they stood crooked where nobody is named).
class _SongTime extends StatelessWidget {
  const _SongTime({required this.music});
  final Music music;
  @override
  Widget build(BuildContext context) => StreamBuilder<Duration>(
        stream: music.positions,
        builder: (context, now) {
          final style = context.type.bodySmall?.copyWith(fontFeatures: const [FontFeature.tabularFigures()]);
          final all = music.length ?? Duration.zero, at = now.data ?? Duration.zero;
          final part = all <= Duration.zero ? 0.0 : (at.inMilliseconds / all.inMilliseconds).clamp(0.0, 1.0);
          return Row(children: [
            Text(formatDuration(at), maxLines: 1, style: style),
            const SizedBox(width: 9),
            Expanded(
              child: ClipRRect(
                key: const ValueKey('song-line'),
                borderRadius: BorderRadius.circular(3),
                child: SizedBox(
                  height: 3,
                  child: Stack(fit: StackFit.expand, children: [
                    ColoredBox(color: context.kb.faint.withValues(alpha: .35)),
                    FractionallySizedBox(
                      alignment: AlignmentDirectional.centerStart,
                      widthFactor: part,
                      child: DecoratedBox(decoration: BoxDecoration(borderRadius: BorderRadius.circular(3), color: context.kb.accent)),
                    ),
                  ]),
                ),
              ),
            ),
            const SizedBox(width: 9),
            Text(all > Duration.zero ? formatDuration(all) : '', maxLines: 1, style: style),
          ]);
        },
      );
}

class _Glass extends StatelessWidget {
  const _Glass({required this.child});
  final Widget child;
  @override
  // Solid, for the names under it showed through; and no blur: that is made again on every frame anything moves below,
  // which on a phone is the cost of a scroll or a page sliding in.
  Widget build(BuildContext context) => ClipRRect(
        borderRadius: BorderRadius.circular(14),
        child: Container(
          decoration: BoxDecoration(color: context.kb.raised, borderRadius: BorderRadius.circular(14), border: Border.all(color: context.kb.line)),
          child: child,
        ),
      );
}

/// Sits on the edge of the screen. Adding is in the middle, because it is wanted from everywhere.
class _Nav extends StatelessWidget {
  const _Nav({required this.tab, required this.onTab, required this.onAdd, this.waits});
  final int tab;
  final String? waits; // what Home has to say, while it is not on screen
  final void Function(int) onTab;
  final VoidCallback onAdd;

  Widget _item(BuildContext context, int i, IconData icon, String label) {
    final on = i == tab, color = on ? context.kb.text : context.kb.faint, news = i == 0 ? waits : null;
    return Expanded(
      child: Tap(
        onTap: () => onTab(i),
        label: news == null ? label : '$label. $news',
        child: Column(mainAxisAlignment: MainAxisAlignment.center, children: [
          AnimatedContainer(duration: const Duration(milliseconds: 200), width: on ? 18 : 0, height: 2, margin: const EdgeInsets.only(bottom: 7), color: context.kb.accent),
          Stack(clipBehavior: Clip.none, children: [
            Icon(icon, size: 22, color: color),
            if (news != null)
              PositionedDirectional(
                key: const ValueKey('home-waits'),
                top: -2,
                end: -5,
                child: Container(width: 9, height: 9, decoration: BoxDecoration(color: context.kb.danger, shape: BoxShape.circle, border: Border.all(color: context.kb.bg, width: 1.5))),
              ),
          ]),
          const SizedBox(height: 4),
          // A long word in a narrow place is drawn smaller, not cut.
          FittedBox(fit: BoxFit.scaleDown, child: Text(label, maxLines: 1, style: context.type.labelSmall?.copyWith(color: color, fontWeight: on ? FontWeight.w600 : FontWeight.w500))),
        ]),
      ),
    );
  }

  @override
  // Solid for the same reason as the music bar: no blur to make again under every scroll.
  Widget build(BuildContext context) => ClipRect(
        child: RepaintBoundary(
          child: Container(
            decoration: BoxDecoration(color: context.kb.bg, border: Border(top: BorderSide(color: context.kb.line))),
            child: SafeArea(
              top: false,
              child: SizedBox(
                height: 62,
                child: Row(children: [
                  _item(context, 0, LucideIcons.house, t('Home')),
                  _item(context, 1, LucideIcons.folder, t('Files')),
                  SizedBox(
                    width: 72,
                    child: Center(
                      child: Tap(
                        onTap: onAdd,
                        label: t('Add'),
                        inkOnTop: true,
                        borderRadius: BorderRadius.circular(13),
                        child: Container(width: 46, height: 46, decoration: BoxDecoration(color: context.kb.text, borderRadius: BorderRadius.circular(13)), child: Icon(LucideIcons.plus, color: context.kb.bg)),
                      ),
                    ),
                  ),
                  _item(context, 2, LucideIcons.images, t('Photos')),
                  _item(context, 3, LucideIcons.settings, t('Settings')),
                ]),
              ),
            ),
          ),
        ),
      );
}

/// What is on its way, over every page: a download started in a video has to show there too, or
/// people tap again. It sits above the bottom bar and the music, where those are.
class TransferBar extends StatelessWidget {
  const TransferBar({super.key});

  /// What was swiped away: hidden, not stopped. A new transfer brings the bar back (K613).
  static final _hidden = <Object>{};
  static final _swiped = ValueNotifier(0);
  static var _known = <Object>{};

  @override
  Widget build(BuildContext context) => ListenableBuilder(
        listenable: Listenable.merge([Transfers.instance, Music.instance, Offline.instance, ServerWorks.instance, PopupWatch.covered, _swiped, _notice]),
        builder: (context, _) {
          final items = Transfers.instance.active.toList(), kept = Offline.instance.coming, works = ServerWorks.instance.going;
          final ids = <Object>{...items.map(identityHashCode), ...kept.map((k) => k.id), ...works.map((w) => w.id)};
          if (!_known.containsAll(ids)) _makeRoom();
          _known = ids;
          // Under a sheet or a dialog, not over its buttons.
          if (ids.isEmpty || Transfers.instance.listShown || PopupWatch.covered.value > 0 || _notice.value != null) return const SizedBox();
          if (_hidden.containsAll(ids)) return const SizedBox();
          _hidden.retainAll(ids); // what has ended is forgotten
          final first = items.firstOrNull, keeps = kept.firstOrNull, others = items.length + kept.length + works.length - 1;
          final work = first == null && keeps == null ? works.first : null; // what the server does, when nothing is on its way
          final fraction = first?.fraction ?? (keeps == null ? work?.fraction : Offline.instance.progress[keeps.id]) ?? 0, percent = (fraction * 100).round();
          final lift = MediaQuery.paddingOf(context).bottom + navSpace + 12 + (Music.instance.shown == null ? 0 : 62);
          return Positioned(
            left: 12,
            right: 12,
            bottom: lift,
            child: Dismissible(
              key: ValueKey(Object.hashAll(ids)),
              direction: DismissDirection.horizontal,
              onDismissed: (_) {
                _hidden.addAll(ids);
                _swiped.value++;
              },
              child: Material(
              type: MaterialType.transparency,
              child: _Glass(
                child: Tap(
                  onTap: () => TransfersScreen.open(navigator.currentState!),
                  child: Padding(
                  padding: const EdgeInsets.fromLTRB(12, 7, 4, 7),
                  child: Row(children: [
                    Ring(value: fraction, size: 30, width: 3.5, child: Icon(work != null ? workIcon(work) : first?.up ?? false ? LucideIcons.arrowUp : LucideIcons.arrowDown, size: 13, color: context.kb.text)),
                    const SizedBox(width: 12),
                    Expanded(child: work != null ? Text(workName(work), maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium) : FileName(first == null ? keeps!.name : (first.vault ? t('Vault file') : first.name), style: context.type.bodyMedium)),
                    const SizedBox(width: 8),
                    Text(others > 0 ? '$percent% +$others' : '$percent%', style: context.type.labelMedium),
                    // This bar lies above the pages, where no tooltip can open: it would only break the bar.
                    Semantics(
                      label: work != null ? t('Stop') : t('Cancel'),
                      button: true,
                      child: IconButton(
                        icon: const Icon(LucideIcons.x, size: 18),
                        onPressed: () => work != null ? stopWork(context, work) : first == null ? Offline.instance.drop(keeps!.id) : Transfers.instance.cancel(first),
                      ),
                    ),
                  ]),
                  ),
                ),
              ),
            ),
            ),
          );
        },
      );
}

/// The music bar on a page that covers the tabs and their dock: a folder opened from the viewer or a
/// shortcut, on top of everything. There the dock's bar was hidden under the page (2026-12-06, the owner).
/// Inside a tab, nothing: the dock has it.
class LonePlayer extends StatelessWidget {
  const LonePlayer({super.key});
  @override
  Widget build(BuildContext context) {
    if (Navigator.of(context) != Navigator.of(context, rootNavigator: true)) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: Music.instance,
      builder: (_, _) => Music.instance.shown == null ? const SizedBox.shrink() : SafeArea(top: false, child: MiniPlayer(key: ValueKey(Music.instance.playing))),
    );
  }
}

class MiniPlayer extends StatefulWidget {
  const MiniPlayer({super.key});
  @override
  State<MiniPlayer> createState() => _MiniPlayerState();
}

class _MiniPlayerState extends State<MiniPlayer> with TickerProviderStateMixin {
  // The bar follows the finger: down as far as it is dragged, and away if let go far enough or with
  // a flick; the song's name slides sideways and the next one comes in from the other side. A first
  // few times the name leans aside a little, once, so it shows that it moves.
  double dy = 0, dx = 0;
  late final settle = AnimationController(vsync: this, duration: const Duration(milliseconds: 220));
  Animation<double>? _run;
  String? hinted;

  @override
  void dispose() {
    settle.dispose();
    super.dispose();
  }

  Future<void> _animate(double from, double to, void Function(double) apply, {Curve curve = Curves.easeOutCubic}) async {
    settle.stop();
    final run = Tween(begin: from, end: to).animate(CurvedAnimation(parent: settle, curve: curve));
    void tick() => setState(() => apply(run.value));
    _run?.removeListener(tick);
    _run = run..addListener(tick);
    settle.reset();
    await settle.forward().orCancel.catchError((_) {});
    run.removeListener(tick);
  }

  Future<void> _hint(String song) async {
    if (hinted == song) return;
    hinted = song;
    final p = await SharedPreferences.getInstance();
    final times = p.getInt('player-hint') ?? 0;
    if (times >= 3 || !mounted) return;
    await p.setInt('player-hint', times + 1);
    await Future.delayed(const Duration(milliseconds: 900));
    if (!mounted || dx != 0) return;
    await _animate(0, -18, (v) => dx = v, curve: Curves.easeInOut);
    if (mounted) await _animate(-18, 0, (v) => dx = v, curve: Curves.easeInOut);
  }

  Future<void> _endSideways(double velocity, double width) async {
    final music = Music.instance;
    final far = min(width * .25, 80.0); // a slow, short swipe counts too
    final next = dx < -far || velocity < -400, back = dx > far || velocity > 400;
    if (!next && !back || music.beside(next ? 1 : -1) == null) return _animate(dx, 0, (v) => dx = v);
    final away = next ? -width : width;
    await _animate(dx, away, (v) => dx = v);
    unawaited(music.skip(next ? 1 : -1));
    dx = -away;
    if (mounted) await _animate(-away, 0, (v) => dx = v);
  }

  Future<void> _endDown(double velocity, double height) async {
    if (dy < height * .45 && velocity < 400) return _animate(dy, 0, (v) => dy = v);
    await _animate(dy, height + 24, (v) => dy = v);
    Music.instance.stop();
    dy = 0;
  }

  @override
  Widget build(BuildContext context) {
    final music = Music.instance, song = music.current!;
    _hint(song.id);
    return LayoutBuilder(builder: (context, box) {
      const height = 58.0;
      return Transform.translate(
        offset: Offset(0, max(-6.0, dy)),
        child: Opacity(
          opacity: (1 - dy / (height * 1.6)).clamp(0, 1).toDouble(),
          child: Padding(
            padding: const EdgeInsets.fromLTRB(12, 0, 12, 8),
            child: GestureDetector(
              onHorizontalDragStart: (_) => settle.stop(),
              onHorizontalDragUpdate: (d) => setState(() => dx += d.delta.dx),
              onHorizontalDragEnd: (d) => _endSideways(d.primaryVelocity ?? 0, box.maxWidth),
              onVerticalDragStart: (_) => settle.stop(),
              onVerticalDragUpdate: (d) => setState(() => dy = max(-6, dy + d.delta.dy)),
              onVerticalDragEnd: (d) => _endDown(d.primaryVelocity ?? 0, height),
              child: _Glass(
                child: Tap(
                  onTap: () => openPlayer(context),
                  borderRadius: BorderRadius.circular(14),
                  child: Padding(
                    padding: const EdgeInsets.fromLTRB(4, 1, 4, 1), // the rest within the clip, for the record's arm
                    child: Row(children: [
                      Expanded(
                        child: ClipRect(
                          child: Transform.translate(
                            offset: Offset(dx, 0),
                            child: Opacity(
                              opacity: (1 - dx.abs() / (box.maxWidth * .6)).clamp(0, 1).toDouble(),
                              child: Padding(
                                padding: const EdgeInsets.fromLTRB(7, 7, 6, 7),
                                child: Row(children: [
                                TurningVinyl(
                                  name: '',
                                  playing: music.playing,
                                  size: 42,
                                  colours: (Color.lerp(context.kb.accent, Colors.white, .16)!, context.kb.accent),
                                ),
                                const SizedBox(width: 12),
                                Expanded(
                                  child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
                                    Text(song.songTitle, maxLines: 1, overflow: TextOverflow.ellipsis, style: context.type.bodyMedium?.copyWith(fontWeight: FontWeight.w600)),
                                    const SizedBox(height: 3),
                                    _SongTime(music: music),
                                  ]),
                                ),
                              ]),
                              ),
                            ),
                          ),
                        ),
                      ),
                      IconButton(tooltip: t(music.playing ? 'Pause' : 'Play'), onPressed: music.toggle, icon: Icon(music.playing ? LucideIcons.pause : LucideIcons.play, size: 22)),
                      IconButton(tooltip: t('Next'), onPressed: music.next, icon: const Icon(LucideIcons.skipForward, size: 20)),
                    ]),
                  ),
                ),
              ),
            ),
          ),
        ),
      );
    });
  }
}

/// The + menu, with where it goes on top (ADR 0080; the owner, 2026-12-23: take a picture straight into the folder shared
/// at home, with nothing to move after): the page one is on, the places used last, those shared with one, any other.
class AddPanel extends StatefulWidget {
  const AddPanel({super.key, required this.app, required this.target, required this.here, required this.outside, required this.text});
  final App app;
  final String target; // the folder on screen, or the top of My files
  final bool here; // it is a folder on screen
  final BuildContext outside; // the page under it: this one is closed when the work begins
  final Future<void> Function(String into) text;
  @override
  State<AddPanel> createState() => _AddPanelState();
}

class _AddPanelState extends State<AddPanel> {
  PutWhere? to; // null: the page
  List<PutWhere> recent = const [];
  List<PutWhere>? others;

  @override
  void initState() {
    super.initState();
    PutWhere.recent().then((r) {
      if (mounted) setState(() => recent = r);
    });
    PutWhere.ofOthers(widget.app.api).then((o) {
      if (mounted) setState(() => others = o);
    });
  }

  Future<void> _other() async {
    final picked = await pickFolderAt(context, widget.app, title: t('Upload to…'), action: t('Choose this folder'), shared: (r) => r.add);
    if (picked == null || !mounted) return;
    final shared = SharedPlace.of(picked.$2);
    final name = shared?.label.split(' › ').last ?? picked.$2.split('/').last;
    final w = PutWhere(picked.$1, name.isEmpty ? t('My files') : name, shared: shared != null);
    setState(() {
      if (!recent.any(w.same)) recent = [w, ...recent];
      to = w;
    });
  }

  @override
  Widget build(BuildContext context) {
    final app = widget.app, api = app.api, out = widget.outside, w = to;
    final folder = w == null || w.album ? widget.target : w.id;
    void go(Future<void> Function() work) {
      Navigator.pop(context);
      if (w != null) unawaited(w.remember());
      work();
    }

    Widget chip(Key key, IconData? icon, String name, bool on, VoidCallback pick) => Padding(
          padding: const EdgeInsetsDirectional.only(end: 8),
          child: ChoiceChip(
            key: key,
            showCheckmark: false,
            avatar: icon == null ? null : Icon(icon, size: 16, color: on ? context.kb.accent : context.kb.muted),
            label: ConstrainedBox(constraints: const BoxConstraints(maxWidth: 170), child: Text(name, maxLines: 1, overflow: TextOverflow.ellipsis)),
            selected: on,
            onSelected: (_) => pick(),
          ),
        );
    return Column(mainAxisSize: MainAxisSize.min, children: [
      SingleChildScrollView(
        scrollDirection: Axis.horizontal,
        padding: const EdgeInsetsDirectional.fromSTEB(Gap.screen, 2, Gap.screen - 8, 6),
        child: Row(children: [
          chip(const ValueKey('to-here'), LucideIcons.folder, widget.here && widget.target != app.me.rootId ? t('This folder') : t('My files'), w == null, () => setState(() => to = null)),
          for (final p in PutWhere.offered(recent, others)) chip(ValueKey('to-${p.id}'), p.album ? LucideIcons.images : p.shared ? LucideIcons.users : LucideIcons.folder, p.name, p.same(w), () => setState(() => to = p)),
          chip(const ValueKey('to-other'), LucideIcons.ellipsis, t('Other…'), false, _other),
        ]),
      ),
      if (w != null && w.album)
        AddSheet(
          photos: () => go(() async {
            String? camera;
            if (await guard(out, () async => camera = await cameraOf(app)) && out.mounted) await uploadMedia(out, api, camera!, album: w.id);
          }),
          camera: () => go(() => capture(out, app, to: w)),
          video: () => go(() => capture(out, app, video: true, to: w)),
        )
      else
        AddSheet(
          photos: () => go(() => uploadMedia(out, api, folder)),
          camera: () => go(() => capture(out, app, into: widget.here ? widget.target : null, to: w)),
          files: () => go(() => uploadInto(out, api, folder)),
          folder: () => go(() => newFolderIn(out, api, folder)),
          text: () => go(() => widget.text(folder)),
          video: () => go(() => capture(out, app, video: true, into: widget.here ? widget.target : null, to: w)),
        ),
    ]);
  }
}

/// What may be added. An album takes pictures only: [files], [folder] and [text] are null there.
///
/// The main three side by side on top, the rest under a title each (K1136), as
/// pCloud has it.
class AddSheet extends StatelessWidget {
  const AddSheet({super.key, required this.photos, required this.camera, required this.video, this.files, this.folder, this.text});
  final VoidCallback photos, camera, video;
  final VoidCallback? files, folder, text;

  @override
  Widget build(BuildContext context) {
    Widget group(String title) => Padding(
          padding: const EdgeInsets.fromLTRB(Gap.screen, 12, Gap.screen, 2),
          child: Align(alignment: AlignmentDirectional.centerStart, child: Text(title, style: context.type.labelMedium?.copyWith(color: context.kb.muted, fontWeight: FontWeight.w600))),
        );
    return Column(mainAxisSize: MainAxisSize.min, children: [
      Padding(
        padding: const EdgeInsets.fromLTRB(8, 4, 8, 10),
        child: Row(children: [
          // Four on top, the video left of the camera (K1308).
          SheetTopAction(LucideIcons.images, t('Photos'), photos, primary: true),
          SheetTopAction(LucideIcons.video, t('Video'), video),
          SheetTopAction(LucideIcons.camera, t('Camera'), camera),
          if (files case final go?) SheetTopAction(LucideIcons.upload, t('Files'), go),
        ]),
      ),
      if (folder != null || text != null) ...[
        Divider(height: 1, color: context.kb.line),
        group(t('Create')),
        if (folder case final go?) SheetItem(dense: true, icon: LucideIcons.folderPlus, label: t('New folder'), onTap: go),
        if (text case final go?) SheetItem(dense: true, icon: LucideIcons.filePlus, label: t('New text document'), onTap: go),
      ],
      const SizedBox(height: 8),
    ]);
  }
}
