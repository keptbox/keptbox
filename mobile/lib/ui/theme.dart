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
  });

  final Color bg, surface, raised, line, text, muted, faint, accent, accentSoft, onAccent, danger, success, warning, glow;

  /// Behind white text: a notice that something worked.
  Color get successSolid => const Color(0xFF2E7D4F);

  bool get isDark => bg.computeLuminance() < .2;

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
    line: Color(0xFF27292B),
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
    final dark = bg.computeLuminance() < .2;
    // The earlier seven drawn as their nearest in the balanced family (K910).
    final shown = switch (a) {
      Accent.blue => shownAccent(a, dark: dark),
      Accent.plum => Accent.cViolet,
      Accent.ember => Accent.cOrange,
      Accent.graphite => Accent.cGraphite,
      Accent.indigo => Accent.cIndigo,
      Accent.teal => Accent.cTeal,
      Accent.green => Accent.cGreen,
      Accent.rose => Accent.cRose,
      _ => a,
    };
    // Light, dark, and what reads on the light one: the owner's three families (K910).
    final (light, darkValue, onLight) = switch (shown) {
      Accent.aBlue => (0xFF1A6FD8, 0xFF8AB4F8, 0xFFFFFFFF),
      Accent.aIndigo => (0xFF3F51B5, 0xFFA5ADEB, 0xFFFFFFFF),
      Accent.aViolet => (0xFF7148C0, 0xFFBDA4EC, 0xFFFFFFFF),
      Accent.aTeal => (0xFF00837A, 0xFF7FD0C6, 0xFFFFFFFF),
      Accent.aGreen => (0xFF2A7D38, 0xFF86CF97, 0xFFFFFFFF),
      Accent.aOrange => (0xFFC55A0E, 0xFFF6AA6A, 0xFFFFFFFF),
      Accent.aRose => (0xFFC2185B, 0xFFF48FB1, 0xFFFFFFFF),
      Accent.aGraphite => (0xFF4F5B66, 0xFFB2BCC6, 0xFFFFFFFF),
      Accent.bBlue => (0xFF0A6CFF, 0xFF3D93FF, 0xFFFFFFFF),
      Accent.bIndigo => (0xFF5150D6, 0xFF7A79F0, 0xFFFFFFFF),
      Accent.bViolet => (0xFFA043D6, 0xFFC77DF0, 0xFFFFFFFF),
      Accent.bTeal => (0xFF0F9FB8, 0xFF4CCBE0, 0xFF14161C),
      Accent.bGreen => (0xFF1F9D4A, 0xFF3ED16E, 0xFF14161C),
      Accent.bOrange => (0xFFE8820C, 0xFFFFA63D, 0xFF14161C),
      Accent.bRose => (0xFFE5245A, 0xFFFF5C80, 0xFFFFFFFF),
      Accent.bGraphite => (0xFF636970, 0xFFA0A6AD, 0xFFFFFFFF),
      Accent.cBlue => (0xFF2F6FDB, 0xFF7FA8F0, 0xFFFFFFFF),
      Accent.cIndigo => (0xFF5B5FC7, 0xFFA3A6EC, 0xFFFFFFFF),
      Accent.cViolet => (0xFF8358C2, 0xFFC2A6EC, 0xFFFFFFFF),
      Accent.cTeal => (0xFF12857A, 0xFF6CC7BC, 0xFFFFFFFF),
      Accent.cGreen => (0xFF2F8A4E, 0xFF7FCB95, 0xFFFFFFFF),
      Accent.cOrange => (0xFFC25E1B, 0xFFF0A36A, 0xFFFFFFFF),
      Accent.cRose => (0xFFC23B63, 0xFFEE9AB2, 0xFFFFFFFF),
      Accent.cGraphite => (0xFF5A6470, 0xFFAEB6C0, 0xFFFFFFFF),
      _ => (0xFF2F6FDB, 0xFF7FA8F0, 0xFFFFFFFF),
    };
    final base = Color(dark ? darkValue : light);
    final (accent, soft, on) = (base.toARGB32(), (dark ? Color.lerp(base, bg, .82)! : Color.lerp(base, Colors.white, .84)!).toARGB32(), dark ? 0xFF14161C : onLight);
    return KB(
      bg: bg,
      surface: surface,
      raised: raised,
      line: line,
      text: text,
      muted: muted,
      faint: faint,
      accent: Color(accent),
      accentSoft: Color(soft),
      onAccent: Color(on),
      danger: danger,
      success: success,
      warning: warning,
      glow: Color(soft),
    );
  }

  @override
  KB copyWith() => this;

  @override
  KB lerp(ThemeExtension<KB>? other, double t) => other is KB && t > .5 ? other : this;
}

/// The accent colours, as on the web (K606, K720). In this order, because the choice is stored by position:
/// new ones only at the end. The order they are shown in is [accentsShown].
enum Accent { blue, plum, ember, graphite, indigo, teal, green, rose, aBlue, aIndigo, aViolet, aTeal, aGreen, aOrange, aRose, aGraphite, bBlue, bIndigo, bViolet, bTeal, bGreen, bOrange, bRose, bGraphite, cBlue, cIndigo, cViolet, cTeal, cGreen, cOrange, cRose, cGraphite }

/// The accents as the Style page shows them (K910): three families of eight, each the owner's choice from
/// a page made to compare them; not chosen, see [shownAccent]. The earlier seven are kept for what
/// was stored and drawn as their nearest in the balanced family.
const accentFamilies = <(String, List<Accent>)>[
  ('Deep and clean', [Accent.aBlue, Accent.aIndigo, Accent.aViolet, Accent.aTeal, Accent.aGreen, Accent.aOrange, Accent.aRose, Accent.aGraphite]),
  ('Vivid', [Accent.bBlue, Accent.bIndigo, Accent.bViolet, Accent.bTeal, Accent.bGreen, Accent.bOrange, Accent.bRose, Accent.bGraphite]),
  ('Balanced', [Accent.cBlue, Accent.cIndigo, Accent.cViolet, Accent.cTeal, Accent.cGreen, Accent.cOrange, Accent.cRose, Accent.cGraphite]),
];

/// How a folder's icon is drawn (K606, K809). In this order, because the choice is stored by position.
/// gradient goes from nearly white to the colour; shaded, quieter, from a little lighter.
enum FolderLook { outline, soft, filled, gradient, shaded }

/// [Accent.blue], the first one's place, is "not chosen": see [shownAccent].
final accentChoice = ValueNotifier(Accent.blue);

/// The accent drawn on a light or a dark ground: not chosen, the balanced blue in the light and the vivid one in
/// the dark (2026-12-14, the owner); chosen, that one on both.
Accent shownAccent(Accent a, {required bool dark}) => a != Accent.blue ? a : (dark ? Accent.bBlue : Accent.cBlue);
final folderLook = ValueNotifier(FolderLook.gradient);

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
  return ThemeData(
    useMaterial3: true,
    brightness: brightness,
    fontFamily: family,
    scaffoldBackgroundColor: c.bg,
    canvasColor: c.bg,
    splashFactory: NoSplash.splashFactory,
    highlightColor: Colors.transparent,
    colorScheme: ColorScheme.fromSeed(seedColor: c.accent, brightness: brightness).copyWith(primary: c.accent, onPrimary: c.onAccent, surface: c.surface, error: c.danger, onSurface: c.text),
    textTheme: type,
    extensions: [c],
    dividerTheme: DividerThemeData(color: c.line, thickness: 1, space: 1),
    // Tabs change with no grey wash over their row in the light theme (K1106).
    tabBarTheme: TabBarThemeData(overlayColor: WidgetStateProperty.all(Colors.transparent), splashFactory: NoSplash.splashFactory, dividerColor: c.line, labelColor: c.text, unselectedLabelColor: c.muted, indicatorColor: c.accent),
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
    textButtonTheme: TextButtonThemeData(style: TextButton.styleFrom(foregroundColor: c.accent, textStyle: type.labelLarge, shape: shape)),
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
