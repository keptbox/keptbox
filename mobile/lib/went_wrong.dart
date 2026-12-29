import 'dart:async';
import 'dart:io' show FileSystemException;

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart' show PlatformException;

import 'api.dart';
import 'backup_log.dart';
import 'i18n.dart';
import 'network_wait.dart' show unreachable;
import 'vault.dart' show VaultError;

/// What went wrong, for the person; its cause goes into the list of errors.
String wordsFor(Object e, StackTrace stack) {
  final away = unreachable(e);
  switch (e) {
    case ApiError():
      unawaited(BackupLog.error('a request', '${e.status} ${e.code} ${e.message}'));
      return e.message;
    case VaultError():
      return e.message;
    case FileSystemException():
      unawaited(BackupLog.error('a file on the phone', e, stack));
    case PlatformException():
      unawaited(BackupLog.error('Android', e, stack));
    default:
      unawaited(BackupLog.error(away ? 'a request' : 'something else', e, stack));
      if (e is Error) FlutterError.reportError(FlutterErrorDetails(exception: e, stack: stack, library: 'KeptBox'));
  }
  return away ? t('This needs a connection to your server.') : t('Something went wrong');
}
