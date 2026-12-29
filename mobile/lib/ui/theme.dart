import 'package:flutter/cupertino.dart' show CupertinoPageTransitionsBuilder;
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

/// The app's own colours. Everything on screen takes them from here, through `context.kb`,
/// so that it looks the same on Android and iOS instead of like either's defaults.
@immutable
class KB extends ThemeExtension<KB> {
  const KB({
    required this.bg,
    required this.surface,
    required this.raised,
    required this.line,
    required this.text,
    required this.muted,
    required this.faint,
    required this.accent,
    required this.accentSoft,
    required this.onAccent,
    required this.danger,
    required this.success,
    required this.warning,
    required this.glow,
    this.folder = const Color(0xFFF7BE31), // yellow unless chosen
  });

  final Color bg, surface, raised, line, text, muted, faint, accent, accentSoft, onAccent, danger, success, warning, glow, folder;

  /// Behind white text: a notice that something worked.
  Color get successSolid => const Color(0xFF2E7D4F);

  bool get isDark => bg.computeLuminance() < .2;

  /// The accent as words and thin icons on the page. A light accent (the yellow) is a fill on a light ground,
  /// with dark words on it, but as words of its own it would not read: there it is darkened until it does
  /// (4.5:1 on the cards). Otherwise the accent itself.
  Color get ink {
    double contrast(Color a, Color b) {
      final (x, y) = (a.computeLuminance(), b.computeLuminance());
      return (x > y ? x + .05 : y + .05) / (x > y ? y + .05 : x + .05);
    }

    if (isDark || contrast(accent, surface) >= 3) return accent;
    var h = HSLColor.fromColor(accent);
    while (h.lightness > .1 && contrast(h.toColor(), surface) < 4.5) {
      h = h.withLightness(h.lightness - .02);
    }
    return h.toColor();
  }

  /// The words under an action and the icons beside a sheet's lines: in the dark nearly the text's own
  /// colour, as greyed words and thin dark icons were hard to make out there (K808); light stays as it was.
  Color get label => isDark ? text.withValues(alpha: .9) : muted;
  Color get icon => isDark ? text.withValues(alpha: .86) : muted;

  // Neutral greys and one blue for what can be done. The dark is the web's, the same values as --kc-* in
  // web/src/app.css (K7206, the owner, 2026-12-12: the app's own had a brown in it); dark_theme_test.dart
  // keeps the two together. Nothing here glows.
  static const dark = KB(
    bg: Color(0xFF131314),
    surface: Color(0xFF1B1C1E),
    raised: Color(0xFF2A2B2E),
    line: Color(0xFF37393C),
    text: Color(0xFFF1F3F4),
    muted: Color(0xFFC4C7C5), // brighter than it was, to read in the dark (K808)
    faint: Color(0xFF9AA0A6),
    accent: Color(0xFF9DB6F2),
    accentSoft: Color(0xFF232A3B),
    onAccent: Color(0xFF10131C),
    danger: Color(0xFFE5675E),
    success: Color(0xFF6FC08D),
    warning: Color(0xFFE0B050),
    glow: Color(0xFF232A3B),
  );

  // True black: on an AMOLED screen those pixels are off. Panels stay just visible against it.
  static const amoled = KB(
    bg: Color(0xFF000000),
    surface: Color(0xFF0C0C0D),
    raised: Color(0xFF1A1B1D),
    line: Color(0xFF34363A), // a little clearer: the lines between rows were hard to see on black (2026-12-20, the owner)
    text: Color(0xFFF1F3F4),
    muted: Color(0xFFC4C7C5),
    faint: Color(0xFF9AA0A6),
    accent: Color(0xFF9DB6F2),
    accentSoft: Color(0xFF1A2030),
    onAccent: Color(0xFF10131C),
    danger: Color(0xFFE5675E),
    success: Color(0xFF6FC08D),
    warning: Color(0xFFE0B050),
    glow: Color(0xFF1A2030),
  );

  // A neutral light grey with white cards, the owner's choice A3 (K1010): the warm ground read yellowish.
  static const light = KB(
    bg: Color(0xFFF4F5F7),
    surface: Color(0xFFFFFFFF),
    raised: Color(0xFFEBEDF0),
    line: Color(0xFFE1E4E8),
    text: Color(0xFF16181D),
    muted: Color(0xFF5D6470),
    faint: Color(0xFF9198A3),
    accent: Color(0xFF2B4FBF),
    accentSoft: Color(0xFFD9E0F4), // a little more colour than before: on a light ground it nearly vanished (K1011)
    onAccent: Color(0xFFFFFFFF),
    danger: Color(0xFFB5402F),
    success: Color(0xFF2F7A4D),
    warning: Color(0xFF9A6A12),
    glow: Color(0xFFE3E7F3),
  );

  /// The same palette with another accent (K606): the web has the same four, in the same colours.
  KB withAccent(Accent a) {
    final dark = _dark;
    final (base, onLight) = _colours(a, dark);
    final (soft, on) = ((dark ? Color.lerp(base, bg, .82)! : Color.lerp(base, Colors.white, .84)!).toARGB32(), dark ? 0xFF14161C : onLight);
    return _with(accent: base, accentSoft: Color(soft), onAccent: Color(on), glow: Color(soft));
  }

  /// The same palette with folders of this colour, apart from the accent (the owner, 2026-12-21): the nine are the same.
  KB withFolders(Accent a) => _with(folder: _colours(a, _dark).$1);

  bool get _dark => bg.computeLuminance() < .2;

  // The colour on this ground, and what reads on the light one: Apple's system colours (the owner's choice, 2026-12-21);
  // the yellow is the owner's own, the same in light and dark. Every earlier accent is drawn as its nearest.
  static (Color, int) _colours(Accent a, bool dark) {
    final (light, darkValue, onLight) = switch (shownAccent(a, dark: dark)) {
      Accent.iIndigo => (0xFF5856D6, 0xFF5E5CE6, 0xFFFFFFFF),
      Accent.iPurple => (0xFFAF52DE, 0xFFBF5AF2, 0xFFFFFFFF),
      Accent.iCyan => (0xFF30B0C7, 0xFF40C8E0, 0xFF14161C),
      Accent.iGreen => (0xFF34C759, 0xFF30D158, 0xFF14161C),
      Accent.iYellow => (0xFFF7BE31, 0xFFF7BE31, 0xFF14161C),
      Accent.iOrange => (0xFFFF9500, 0xFFFF9F0A, 0xFF14161C),
      Accent.iPink => (0xFFFF2D55, 0xFFFF375F, 0xFFFFFFFF),
      Accent.iGray => (0xFF8E8E93, 0xFF98989D, 0xFF14161C),
      _ => (0xFF007AFF, 0xFF0A84FF, 0xFFFFFFFF),
    };
    return (Color(dark ? darkValue : light), onLight);
  }

  KB _with({Color? accent, Color? accentSoft, Color? onAccent, Color? glow, Color? folder}) => KB(
        bg: bg,
        surface: surface,
        raised: raised,
        line: line,
        text: text,
        muted: muted,
        faint: faint,
        accent: accent ?? this.accent,
        accentSoft: accentSoft ?? this.accentSoft,
        onAccent: onAccent ?? this.onAccent,
        danger: danger,
        success: success,
        warning: warning,
        glow: glow ?? this.glow,
        folder: folder ?? this.folder,
      );

  @override
  KB copyWith() => this;

  @override
  KB lerp(ThemeExtension<KB>? other, double t) => other is KB && t > .5 ? other : this;
}

/// The accent colours, as on the web (K606, K720). In this order, because the choice is stored by position:
/// new ones only at the end. The order they are shown in is [accentChoices].
enum Accent {
  blue, plum, ember, graphite, indigo, teal, green, rose, aBlue, aIndigo, aViolet, aTeal, aGreen, aYellow, aRose, aGraphite,
  bBlue, bIndigo, bViolet, bTeal, bGreen, bOrange, bRose, bGraphite, cBlue, cIndigo, cViolet, cTeal, cGreen, cYellow, cRose, cGraphite,
  iBlue, iIndigo, iPurple, iCyan, iGreen, iYellow, iOrange, iPink, iGray,
}

/// The accents as the Style page shows them: Apple's system colours, chosen by the owner from three systems
/// side by side (2026-12-21; until then three families of eight, K910). Those and the earlier ones are kept
/// for what was stored, drawn as their nearest: see [shownAccent].
const accentChoices = [Accent.iBlue, Accent.iIndigo, Accent.iPurple, Accent.iCyan, Accent.iGreen, Accent.iYellow, Accent.iOrange, Accent.iPink, Accent.iGray];

/// How a folder's icon is drawn (K606, K809). In this order, because the choice is stored by position.
/// gradient goes from nearly white to the colour; shaded, quieter, from a little lighter.
enum FolderLook { outline, soft, filled, gradient, shaded, twoTone }

/// What is on a file's page: a few letters, or a symbol of its type (the owner, 2026-12-29). Stored by position.
enum FileLook { letters, symbols }

/// [Accent.blue], the first one's place, is "not chosen": see [shownAccent].
final accentChoice = ValueNotifier(Accent.blue);

/// The accent drawn: one of [accentChoices]. Not chosen, the blue; one stored from before, its nearest. The same
/// on a light and a dark ground ([dark] is kept for the callers that ask).
Accent shownAccent(Accent a, {required bool dark}) => switch (a) {
      Accent.iBlue || Accent.iIndigo || Accent.iPurple || Accent.iCyan || Accent.iGreen || Accent.iYellow || Accent.iOrange || Accent.iPink || Accent.iGray => a,
      Accent.indigo || Accent.aIndigo || Accent.bIndigo || Accent.cIndigo => Accent.iIndigo,
      Accent.plum || Accent.aViolet || Accent.bViolet || Accent.cViolet => Accent.iPurple,
      Accent.teal || Accent.aTeal || Accent.bTeal || Accent.cTeal => Accent.iCyan,
      Accent.green || Accent.aGreen || Accent.bGreen || Accent.cGreen => Accent.iGreen,
      Accent.aYellow || Accent.cYellow => Accent.iYellow,
      Accent.ember || Accent.bOrange => Accent.iOrange,
      Accent.rose || Accent.aRose || Accent.bRose || Accent.cRose => Accent.iPink,
      Accent.graphite || Accent.aGraphite || Accent.bGraphite || Accent.cGraphite => Accent.iGray,
      _ => Accent.iBlue,
    };
final folderLook = ValueNotifier(FolderLook.twoTone);

/// Letters unless chosen otherwise: people know their files by them.
final fileLook = ValueNotifier(FileLook.letters);

/// The folders' colour, one of [accentChoices] and apart from the accent: yellow unless chosen (the owner, 2026-12-21).
final folderColour = ValueNotifier(Accent.iYellow);

extension KBContext on BuildContext {
  KB get kb => Theme.of(this).extension<KB>()!;
  TextTheme get type => Theme.of(this).textTheme;
}

/// Space and shape, in one place.
class Gap {
  static const screen = 20.0;
  static const radius = 12.0;
  static const small = 14.0;
}

/// Pages slide a little and fade: quick, and the same on both platforms.
class _Slide extends PageTransitionsBuilder {
  const _Slide();
  // Flutter's 0.3 s was felt at every page opened and left.
  @override
  Duration get transitionDuration => const Duration(milliseconds: 200);
  @override
  Duration get reverseTransitionDuration => const Duration(milliseconds: 160);
  @override
  Widget buildTransitions<T>(PageRoute<T> route, BuildContext? context, Animation<double> animation, Animation<double> secondary, Widget child) {
    final curved = CurvedAnimation(parent: animation, curve: Curves.easeOutCubic, reverseCurve: Curves.easeInCubic);
    return FadeTransition(
      opacity: curved,
      child: SlideTransition(position: Tween(begin: const Offset(.06, 0), end: Offset.zero).animate(curved), child: child),
    );
  }
}

/// A page on black, whatever the theme: the phone's bars are black as well, with light icons.
class OnBlack extends StatelessWidget {
  const OnBlack({super.key, required this.child});
  final Widget child;
  static const bars = SystemUiOverlayStyle(
    statusBarColor: Colors.transparent,
    statusBarIconBrightness: Brightness.light,
    statusBarBrightness: Brightness.dark,
    systemNavigationBarColor: Colors.black,
    systemNavigationBarIconBrightness: Brightness.light,
    systemNavigationBarContrastEnforced: false,
  );

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return AnnotatedRegion(
      value: bars,
      child: Theme(data: theme.copyWith(appBarTheme: theme.appBarTheme.copyWith(systemOverlayStyle: bars)), child: child),
    );
  }
}

/// The phone's own bars, above and below: the page's colour under them. Up to Android 14 the phone paints them
/// itself when not told: a grey strip above a light page and a black one below it.
SystemUiOverlayStyle phoneBars(KB kb, Brightness brightness) {
  final dark = brightness == Brightness.dark, icons = dark ? Brightness.light : Brightness.dark;
  return (dark ? SystemUiOverlayStyle.light : SystemUiOverlayStyle.dark).copyWith(
    statusBarColor: Colors.transparent,
    systemNavigationBarColor: kb.bg,
    systemNavigationBarIconBrightness: icons,
    systemNavigationBarContrastEnforced: false, // from Android 15 on the page itself is under the buttons
  );
}

ThemeData themeOf(KB c, Brightness brightness) {
  const family = 'Instrument Sans';
  TextStyle s(double size, FontWeight weight, Color color, {double spacing = 0, double height = 1.3}) =>
      TextStyle(fontFamily: family, fontSize: size, fontWeight: weight, color: color, letterSpacing: spacing, height: height);
  final type = TextTheme(
    displaySmall: s(30, FontWeight.w600, c.text, spacing: -.8, height: 1.12),
    headlineMedium: s(26, FontWeight.w600, c.text, spacing: -.6, height: 1.15),
    headlineSmall: s(21, FontWeight.w600, c.text, spacing: -.4, height: 1.2),
    titleLarge: s(18, FontWeight.w600, c.text, spacing: -.25),
    titleMedium: s(15.5, FontWeight.w600, c.text, spacing: -.12),
    titleSmall: s(13.5, FontWeight.w600, c.muted),
    bodyLarge: s(15.5, FontWeight.w400, c.text, spacing: -.08, height: 1.42),
    bodyMedium: s(14, FontWeight.w400, c.text, spacing: -.05, height: 1.42),
    bodySmall: s(12.5, FontWeight.w400, c.muted, height: 1.36),
    labelLarge: s(15, FontWeight.w600, c.text, spacing: -.1),
    labelMedium: s(12.5, FontWeight.w500, c.muted),
    labelSmall: s(11, FontWeight.w500, c.muted, spacing: .1),
  );
  final field = OutlineInputBorder(borderRadius: BorderRadius.circular(12), borderSide: BorderSide(color: c.line));
  final shape = RoundedRectangleBorder(borderRadius: BorderRadius.circular(12));
  final splash = c.text.withValues(alpha: c.isDark ? .10 : .08);
  return ThemeData(
    useMaterial3: true,
    brightness: brightness,
    fontFamily: family,
    scaffoldBackgroundColor: c.bg,
    canvasColor: c.bg,
    splashFactory: InkRipple.splashFactory,
    splashColor: splash,
    highlightColor: c.text.withValues(alpha: c.isDark ? .06 : .05),
    colorScheme: ColorScheme.fromSeed(seedColor: c.accent, brightness: brightness).copyWith(primary: c.accent, onPrimary: c.onAccent, surface: c.surface, error: c.danger, onSurface: c.text),
    textTheme: type,
    extensions: [c],
    dividerTheme: DividerThemeData(color: c.line, thickness: 1, space: 1),
    tabBarTheme: TabBarThemeData(
      overlayColor: WidgetStateProperty.resolveWith((states) => states.contains(WidgetState.pressed) ? splash : Colors.transparent),
      dividerColor: c.line,
      labelColor: c.text,
      unselectedLabelColor: c.muted,
      indicatorColor: c.accent,
    ),
    appBarTheme: AppBarTheme(
      backgroundColor: c.bg,
      surfaceTintColor: Colors.transparent,
      foregroundColor: c.text,
      elevation: 0,
      scrolledUnderElevation: 0,
      centerTitle: false,
      titleTextStyle: type.titleLarge,
      systemOverlayStyle: phoneBars(c, brightness),
    ),
    inputDecorationTheme: InputDecorationTheme(
      filled: true,
      fillColor: c.surface,
      contentPadding: const EdgeInsets.symmetric(horizontal: 18, vertical: 17),
      border: field,
      enabledBorder: field,
      focusedBorder: field.copyWith(borderSide: BorderSide(color: c.accent, width: 1.6)),
      labelStyle: type.bodyMedium?.copyWith(color: c.muted),
      hintStyle: type.bodyMedium?.copyWith(color: c.faint),
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(backgroundColor: c.accent, foregroundColor: c.onAccent, minimumSize: const Size(64, 52), shape: shape, textStyle: type.labelLarge),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(foregroundColor: c.text, minimumSize: const Size(64, 52), shape: shape, side: BorderSide(color: c.line), textStyle: type.labelLarge),
    ),
    textButtonTheme: TextButtonThemeData(style: TextButton.styleFrom(foregroundColor: c.ink, textStyle: type.labelLarge, shape: shape)),
    // Phones: the full width less a margin (a minimum over the room left yields to it). Tablets: 560.
    dialogTheme: DialogThemeData(insetPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 24), constraints: const BoxConstraints(minWidth: 560, maxWidth: 560), backgroundColor: c.surface, surfaceTintColor: Colors.transparent, shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(Gap.radius)), titleTextStyle: type.titleLarge, contentTextStyle: type.bodyMedium),
    snackBarTheme: SnackBarThemeData(
      behavior: SnackBarBehavior.floating,
      backgroundColor: c.raised,
      contentTextStyle: type.bodyMedium,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(16), side: BorderSide(color: c.line)),
      insetPadding: const EdgeInsets.fromLTRB(16, 0, 16, 92),
      elevation: 0,
    ),
    switchTheme: SwitchThemeData(
      thumbColor: WidgetStateProperty.resolveWith((s) => s.contains(WidgetState.selected) ? c.onAccent : c.muted),
      trackColor: WidgetStateProperty.resolveWith((s) => s.contains(WidgetState.selected) ? c.accent : c.raised),
      trackOutlineColor: WidgetStateProperty.all(Colors.transparent),
    ),
    progressIndicatorTheme: ProgressIndicatorThemeData(color: c.accent, linearTrackColor: c.raised, circularTrackColor: c.raised),
    pageTransitionsTheme: const PageTransitionsTheme(builders: {TargetPlatform.android: _Slide(), TargetPlatform.iOS: CupertinoPageTransitionsBuilder()}),
  );
}
