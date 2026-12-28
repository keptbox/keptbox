import 'package:flutter/services.dart';

import 'share_in.dart' show platform;

/// Puts [text] on the phone's clipboard. A [secret] is marked as one: what was copied shows in the corner of the screen from Android 13 on,
/// and then it shows dots; a keyboard that keeps what was copied leaves it out.
Future<void> copyText(String text, {bool secret = false}) async {
  if (secret) {
    try {
      return await platform.invokeMethod('copySecret', {'text': text});
    } on MissingPluginException {
      // An iPhone, a computer: no such mark there.
    } on PlatformException {
      // Copied without the mark: better than not at all, for it is shown only this once.
    }
  }
  await Clipboard.setData(ClipboardData(text: text));
}
