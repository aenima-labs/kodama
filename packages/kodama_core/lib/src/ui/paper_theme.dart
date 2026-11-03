import 'dart:ui' as ui;

import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';

import 'ink/paper_stain.dart';

/// Which paper the presence screens are drawn on. [system] follows the
/// platform's light / dark setting.
enum PaperMode {
  system('System'),
  light('Light'),
  dark('Dark');

  const PaperMode(this.label);

  final String label;

  static const fallback = PaperMode.system;

  static PaperMode fromName(String? name) =>
      values.firstWhere((mode) => mode.name == name, orElse: () => fallback);
}

/// Colours for one paper. Ground, ring and tree are all the same cold-press
/// sheet recoloured, so the tooth runs straight through the mark.
class PaperPalette {
  const PaperPalette({
    required this.brightness,
    required this.ground,
    required this.ring,
    required this.tree,
    required this.text,
    required this.mote,
  });

  final Brightness brightness;
  final Color ground;
  final Color ring;
  final Color tree;

  /// Name, wordmark and other type laid on the ground.
  final Color text;

  /// Stardust tint. Pale gold glows on forest; on parchment it vanishes,
  /// so the light paper takes a deeper leaf.
  final Color mote;

  /// Icon on the gold dab. Forest ink, on leaf, in either paper.
  Color get iconOnStroke => KodamaColors.background;

  /// Icon on the ground. Deeper leaf on parchment, pale gold on forest —
  /// quiet, and still readable.
  Color get iconRest => mote;

  /// Gold leaf on parchment.
  static const light = PaperPalette(
    brightness: Brightness.light,
    ground: KodamaColors.mark,
    ring: KodamaColors.gold,
    tree: KodamaColors.gold,
    text: KodamaColors.background,
    mote: KodamaColors.goldDeep,
  );

  /// Gold leaf on forest-deep.
  static const dark = PaperPalette(
    brightness: Brightness.dark,
    ground: KodamaColors.background,
    ring: KodamaColors.gold,
    tree: KodamaColors.gold,
    text: KodamaColors.mark,
    mote: KodamaColors.goldPale,
  );

  /// [mode] resolved against the platform's [platform] brightness.
  static PaperPalette resolve(PaperMode mode, Brightness platform) {
    final brightness = switch (mode) {
      PaperMode.light => Brightness.light,
      PaperMode.dark => Brightness.dark,
      PaperMode.system => platform,
    };
    return brightness == Brightness.dark ? dark : light;
  }

  /// The palette for the nearest [PaperModeScope] (system when there is
  /// none).
  static PaperPalette of(BuildContext context) => resolve(
    PaperModeScope.maybeOf(context) ?? PaperMode.system,
    MediaQuery.platformBrightnessOf(context),
  );
}

/// Supplies the [PaperMode] below it; apps feed it from the persisted
/// setting, the trial screen pins one per side.
class PaperModeScope extends InheritedWidget {
  const PaperModeScope({super.key, required this.mode, required super.child});

  final PaperMode mode;

  static PaperMode? maybeOf(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<PaperModeScope>()?.mode;

  @override
  bool updateShouldNotify(PaperModeScope oldWidget) => oldWidget.mode != mode;
}

/// Paper texture positioned for one painter. The sheet is pinned to the
/// top-left of the screen, so [origin] is the painter's own global
/// position, read at paint time: every ground and mark cut from the paper
/// lines up wherever layout put it.
class PaperInk {
  const PaperInk({required this.texture, required this.origin});

  /// Paper for the painter under [key].
  PaperInk.at(this.texture, GlobalKey key) : origin = (() => globalOf(key));

  final ui.Image texture;
  final Offset Function() origin;

  /// A fill in [colour] cut from the paper. [colour]'s alpha fades the
  /// fill; the grain itself stays at [levels].
  Paint paint(Color colour, {double levels = PaperStain.inkLevels}) {
    final at = origin();
    const s = PaperTexture.scale;
    // White, not black. Impeller (macOS and web) multiplies paint.color
    // into the shader. PaintMask.coverage is black, which blanks the sheet
    // there; the phone's renderer kept only the alpha and still showed the
    // paper. The colour itself is already in the shader's color filter.
    return PaperStain.paint(
      texture: texture,
      placement: Matrix4.translationValues(-at.dx, -at.dy, 0)
        ..scaleByDouble(s, s, 1, 1),
      colour: colour,
      levels: levels,
    )..color = Color.from(alpha: colour.a, red: 1, green: 1, blue: 1);
  }

  static Offset globalOf(GlobalKey key) {
    final box = key.currentContext?.findRenderObject() as RenderBox?;
    if (box == null || !box.attached || !box.hasSize) return Offset.zero;
    return box.localToGlobal(Offset.zero);
  }
}

/// The paper and palette in force below a [PaperSurface].
class PaperSheet extends InheritedWidget {
  const PaperSheet({
    super.key,
    required this.texture,
    required this.palette,
    required super.child,
  });

  /// Null until the texture decodes (and in widget tests).
  final ui.Image? texture;
  final PaperPalette palette;

  static PaperSheet? maybeOf(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<PaperSheet>();

  /// Paper for the painter under [key], or null for flat colour.
  PaperInk? inkFor(GlobalKey key) {
    final texture = this.texture;
    return texture == null ? null : PaperInk.at(texture, key);
  }

  @override
  bool updateShouldNotify(PaperSheet oldWidget) =>
      oldWidget.texture != texture || oldWidget.palette != palette;
}

/// Cold-press ground in the current [PaperPalette] with [child] on top.
/// Marks below it pick the paper up from [PaperSheet].
class PaperSurface extends StatefulWidget {
  const PaperSurface({super.key, required this.child});

  final Widget child;

  @override
  State<PaperSurface> createState() => _PaperSurfaceState();
}

class _PaperSurfaceState extends State<PaperSurface> with PaperTextureState {
  @override
  Widget build(BuildContext context) {
    final palette = PaperPalette.of(context);
    // One sheet for the screen. A lock, session, or settings page that
    // asks for paper again keeps the sheet already behind it, so the
    // tooth does not restart at the page boundary.
    final ancestor = PaperSheet.maybeOf(context);
    if (ancestor != null && ancestor.palette == palette) {
      return widget.child;
    }
    return PaperSheet(
      texture: paperTexture,
      palette: palette,
      child: Stack(
        fit: StackFit.expand,
        children: [
          PaperGround(colour: palette.ground, texture: paperTexture),
          widget.child,
        ],
      ),
    );
  }
}

/// Full-bleed cold-press ground in [colour]. Flat [colour] until the
/// texture has decoded (and in widget tests, where it never does).
class PaperGround extends StatefulWidget {
  const PaperGround({super.key, required this.colour, required this.texture});

  final Color colour;
  final ui.Image? texture;

  @override
  State<PaperGround> createState() => _PaperGroundState();
}

class _PaperGroundState extends State<PaperGround> {
  final _key = GlobalKey();

  @override
  Widget build(BuildContext context) {
    final texture = widget.texture;
    return SizedBox.expand(
      key: _key,
      child: CustomPaint(
        painter: _GroundPainter(
          widget.colour,
          texture == null ? null : PaperInk.at(texture, _key),
        ),
      ),
    );
  }
}

class _GroundPainter extends CustomPainter {
  _GroundPainter(this.colour, this.paper);

  final Color colour;
  final PaperInk? paper;

  @override
  void paint(Canvas canvas, Size size) {
    final rect = Offset.zero & size;
    // Solid ground first, so a shader that fails to cover still leaves
    // the sheet colour instead of the window.
    canvas.drawRect(rect, Paint()..color = colour);
    final ink = paper?.paint(colour, levels: PaperStain.groundLevels);
    if (ink != null) canvas.drawRect(rect, ink);
  }

  @override
  bool shouldRepaint(covariant _GroundPainter oldDelegate) =>
      oldDelegate.colour != colour ||
      oldDelegate.paper?.texture != paper?.texture;
}

/// Resolves the paper texture for a [State] and keeps it until disposal.
mixin PaperTextureState<T extends StatefulWidget> on State<T> {
  ImageStream? _paperStream;
  ImageStreamListener? _paperListener;
  ui.Image? paperTexture;

  @override
  void initState() {
    super.initState();
    final stream = PaperTexture.image.resolve(const ImageConfiguration());
    final listener = ImageStreamListener((info, _) {
      if (mounted) setState(() => paperTexture = info.image);
    });
    stream.addListener(listener);
    _paperStream = stream;
    _paperListener = listener;
  }

  @override
  void dispose() {
    final listener = _paperListener;
    if (listener != null) _paperStream?.removeListener(listener);
    super.dispose();
  }
}
