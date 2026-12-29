import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api.dart';
import '../app_login.dart';
import '../i18n.dart';
import '../share_in.dart' show noteError, platform;
import '../ui/theme.dart';
import '../ui/widgets.dart';

class LoginScreen extends StatefulWidget {
  const LoginScreen({super.key, required this.onSignedIn, this.makeApi});
  final FutureOr<void> Function(Api, Me) onSignedIn;
  final Api Function(String server)? makeApi;
  @override
  State<LoginScreen> createState() => _LoginScreenState();
}

/// The address last signed in at, kept after signing out.
const lastServerKey = 'last-server';

class _LoginScreenState extends State<LoginScreen> {
  final server = TextEditingController();

  @override
  void initState() {
    super.initState();
    SharedPreferences.getInstance().then((p) {
      final last = p.getString(lastServerKey);
      if (last != null && mounted && server.text.isEmpty) setState(() => server.text = typed = last);
    });
  }

  String typed = ''; // the address as it was when the person stopped typing
  Timer? _settle;

  @override
  void dispose() {
    _settle?.cancel();
    super.dispose();
  }

  final login = TextEditingController();
  final password = TextEditingController();
  final code = TextEditingController();
  bool needCode = false, busy = false, showPassword = false;
  String? error;

  Future<void> _submit() async {
    if (server.text.trim().isEmpty) return setState(() => error = t('Enter the server address first.'));
    setState(() {
      busy = true;
      error = null;
    });
    final api = (widget.makeApi ?? Api.new)(server.text);
    try {
      final me = await api.login(login.text.trim(), password.text, code: code.text.trim());
      await widget.onSignedIn(api, me);
    } on ApiError catch (e) {
      setState(() {
        if (e.code == 'totp_required') {
          needCode = true;
        } else {
          error = e.message;
        }
      });
    } on FormatException {
      setState(() => error = t('Cannot reach the server. Check your connection.'));
    } catch (e, stack) {
      // A button must never do nothing.
      noteError('sign-in: $e\n$stack');
      if (mounted) setState(() => error = t('Something went wrong'));
    } finally {
      if (mounted) setState(() => busy = false);
    }
  }

  // Passkeys work in the browser with no setup on the server, so that is where this happens.
  Future<void> _inBrowser() async {
    if (server.text.trim().isEmpty) return setState(() => error = t('Enter the server address first.'));
    setState(() => error = null);
    try {
      await platform.invokeMethod('openBrowser', await startAppLogin(server.text));
    } on PlatformException {
      setState(() => error = t('Something went wrong'));
    } on MissingPluginException {
      setState(() => error = t('Something went wrong'));
    }
  }

  @override
  Widget build(BuildContext context) {
    final kb = context.kb;
    return Scaffold(
      body: Stack(children: [
        SafeArea(
          child: Center(
            child: SingleChildScrollView(
              padding: const EdgeInsets.all(24),
              child: AutofillGroup(
                child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.stretch, children: [
                  const Align(alignment: AlignmentDirectional.centerStart, child: Logo(size: 64)),
                  const SizedBox(height: 22),
                  Text('KeptBox', style: context.type.displaySmall),
                  const SizedBox(height: 6),
                  Text(t('Your files, on your own server.'), style: context.type.bodyLarge?.copyWith(color: kb.muted)),
                  const SizedBox(height: 28),
                  TextField(
                    controller: server,
                    keyboardType: TextInputType.url,
                    autocorrect: false,
                    // Judged once it is typed: a pause, or leaving the field. Not at every key, where it
                    // came and went with each dot.
                    onChanged: (_) {
                      _settle?.cancel();
                      _settle = Timer(const Duration(milliseconds: 900), () {
                        if (mounted) setState(() => typed = server.text);
                      });
                    },
                    onTapOutside: (_) => setState(() => typed = server.text),
                    onEditingComplete: () {
                      setState(() => typed = server.text);
                      FocusScope.of(context).nextFocus();
                    },
                    decoration: InputDecoration(labelText: t('Server address'), hintText: 'https://kept.example.com'),
                  ),
                  if (notEncrypted(typed))
                    Padding(
                      padding: const EdgeInsets.only(top: 8),
                      // A note, not an error: it may be on purpose, and the sign-in still works.
                      child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
                        Padding(padding: const EdgeInsets.only(top: 2, right: 6), child: Icon(LucideIcons.info, size: 15, color: kb.ink)),
                        Expanded(child: Text(t('This address is not encrypted: your password and files could be read on the way. Use https.'), style: context.type.bodySmall?.copyWith(color: kb.ink))),
                      ]),
                    ),
                  const SizedBox(height: 12),
                  TextField(
                    controller: login,
                    autocorrect: false,
                    autofillHints: const [AutofillHints.username],
                    decoration: InputDecoration(labelText: t('Username or email')),
                  ),
                  const SizedBox(height: 12),
                  TextField(
                    controller: password,
                    obscureText: !showPassword,
                    enableIMEPersonalizedLearning: false,
                    autofillHints: const [AutofillHints.password],
                    decoration: InputDecoration(
                      labelText: t('Password'),
                      suffixIcon: IconButton(
                        tooltip: t(showPassword ? 'Hide what you typed' : 'Show what you typed'),
                        icon: Icon(showPassword ? LucideIcons.eyeOff : LucideIcons.eye, size: 20, color: kb.muted),
                        onPressed: () => setState(() => showPassword = !showPassword),
                      ),
                    ),
                    onSubmitted: (_) => _submit(),
                  ),
                  if (needCode) ...[
                    const SizedBox(height: 12),
                    TextField(
                      controller: code,
                      autofocus: true,
                      autofillHints: const [AutofillHints.oneTimeCode],
                      decoration: InputDecoration(labelText: t('Code from your app, or a recovery code')),
                    ),
                  ],
                  if (error != null) ...[
                    const SizedBox(height: 12),
                    Text(error!, style: TextStyle(color: kb.danger)),
                  ],
                  const SizedBox(height: 20),
                  FilledButton(onPressed: busy ? null : _submit, child: Text(busy ? t('Signing in…') : t('Sign in'))),
                  const SizedBox(height: 10),
                  OutlinedButton.icon(onPressed: busy ? null : _inBrowser, icon: const Icon(LucideIcons.fingerprintPattern, size: 19), label: Text(t('Sign in with a passkey'))),
                ]),
              ),
            ),
          ),
        ),
      ]),
    );
  }
}
