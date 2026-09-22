import 'package:aenima_brand/aenima_brand.dart';
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kodama_core/ui.dart';

import '../../service/onboarding_labels.dart';
import '../../service/onboarding_screen_tracker.dart';
import '../../service/onboarding_service.dart';
import '../../ui/kodama_onboarding_scaffold.dart';
import '../donor_screen.dart' show DonorNotifier, donorProvider;

/// A scrollable self-portrait transcript: every item already answered in
/// this session scrolls above as a compact Q&A row (tap one to edit it —
/// see [_editingIndex]), and the next unanswered item (Likert slider, or a
/// text field for open-response instruments like CRT-2) is pinned at the
/// end — so a donor can always see what they've already told Kodama in
/// this sitting, and reopening a completed session shows the whole thing
/// back to them, editable. Answers upsert immediately so leaving the route
/// is a pause, not a loss. Scoring an item eases that card into a compact
/// row and reveals the next question, so the transcript doesn't pop.
///
/// Also keeps the live voice agent (which stays connected underneath this
/// screen) informed of which item is on screen via
/// `DonorNotifier.publishQuestionnaireFocus`/`clearQuestionnaireFocus`, so
/// it doesn't proactively raise a new topic while the donor is filling
/// this out, and has the right context if they do speak — see
/// `docs/api/datachannel.md`'s `questionnaire.focus` entry.
class QuestionnaireFormScreen extends ConsumerStatefulWidget {
  final OnboardingService service;
  final String? ref;

  /// When set, called instead of `Navigator.pop()` once the form reports
  /// `complete` — used by [DonorPaneShell] to switch back to the
  /// self-portrait overview in place rather than popping the session.
  final VoidCallback? onComplete;

  /// False when hosted inside [DonorPaneShell].
  final bool showCloseButton;

  const QuestionnaireFormScreen({
    super.key,
    required this.service,
    this.ref,
    this.onComplete,
    this.showCloseButton = true,
  });

  @override
  ConsumerState<QuestionnaireFormScreen> createState() =>
      _QuestionnaireFormScreenState();
}

class _QuestionnaireFormScreenState
    extends ConsumerState<QuestionnaireFormScreen> {
  OnboardingForm? _form;
  int _index = 0;
  int? _editingIndex;
  bool _loading = true;
  bool _submitting = false;
  String? _error;

  /// Item id of a question that should grow into view. Cleared once the
  /// reveal finishes so a later rebuild (scrolling it off and back) doesn't
  /// play the entrance again.
  String? _enteringId;
  final _text = TextEditingController();
  final _editText = TextEditingController();
  final _scroll = ScrollController();

  // Captured in initState, not via `late final x = ref.read(...)`.
  // Dart lazy-inits those on first access, so a swipe-away before the
  // form loads would run `ref.read` inside dispose() and throw.
  late final OnboardingScreenOpenCountNotifier _openCount;
  late final DonorNotifier _voiceNotifier;

  @override
  void initState() {
    super.initState();
    _openCount = ref.read(onboardingScreenOpenCountProvider.notifier);
    _voiceNotifier = ref.read(donorProvider.notifier);
    // Deferred: providers can't be modified mid-build, and initState runs
    // during this screen's very first build.
    Future.microtask(_openCount.increment);
    _load();
  }

  @override
  void dispose() {
    // Deferred for the same reason the increment is: Riverpod disallows
    // modifying providers synchronously during a widget-tree teardown pass,
    // which dispose() always runs inside of.
    Future.microtask(_openCount.decrement);
    // Not a provider write (just a data-channel publish), so unlike the
    // above this is safe to fire directly rather than deferring it.
    _voiceNotifier.clearQuestionnaireFocus();
    _text.dispose();
    _editText.dispose();
    _scroll.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
    });
    try {
      var form = await widget.service.fetchForm(ref: widget.ref);
      if (form.needsSkip.isNotEmpty) {
        await widget.service.skip(form.needsSkip);
        form = await widget.service.fetchForm(ref: widget.ref ?? form.ref);
      }
      if (!mounted) return;
      setState(() {
        _form = form;
        _index = form.firstUnansweredIndex;
        _loading = false;
        _text.clear();
      });
      _scrollToEndSoon();
      _publishFocus();
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e.toString();
        _loading = false;
      });
    }
  }

  Future<void> _submit(String response) async {
    final form = _form;
    if (form == null || _submitting) return;
    final seq = form.sequence;
    if (_index >= seq.length) return;
    final step = seq[_index];
    setState(() => _submitting = true);
    try {
      final result = await widget.service.submitAnswer(
        bank: form.bank,
        ref: form.ref,
        itemId: step.item.id,
        response: response,
      );
      if (!mounted) return;
      if (result.complete) {
        if (widget.onComplete != null) {
          widget.onComplete!();
        } else {
          Navigator.of(context).pop();
        }
        return;
      }
      final refreshed = await widget.service.fetchForm(ref: form.ref);
      if (!mounted) return;
      final next = refreshed.firstUnansweredIndex;
      final previousId = _index < form.sequence.length
          ? form.sequence[_index].item.id
          : null;
      final nextId = next < refreshed.sequence.length
          ? refreshed.sequence[next].item.id
          : null;
      final motion = !MediaQuery.disableAnimationsOf(context);
      final revealing = motion && nextId != null && nextId != previousId;
      setState(() {
        _form = refreshed;
        _index = next;
        _submitting = false;
        _text.clear();
        _enteringId = revealing ? nextId : null;
      });
      // Leave the scroll offset alone while the row settles. Nudging it
      // shifts every line already on screen and the scores shimmer.
      if (!revealing) _scrollToEndSoon();
      _publishFocus();
    } catch (e) {
      if (!mounted) return;
      setState(() => _submitting = false);
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('Could not save: $e')));
    }
  }

  void _startEdit(int index) {
    if (_submitting) return;
    final seq = _form?.sequence ?? const [];
    if (index < 0 || index >= seq.length) return;
    setState(() {
      _editingIndex = index;
      _editText.text = seq[index].item.response;
    });
    _publishFocus();
  }

  void _cancelEdit() {
    setState(() {
      _editingIndex = null;
      _editText.clear();
    });
    _publishFocus();
  }

  /// Re-submits an already-answered item's response — unlike [_submit],
  /// never pops the route on `result.complete` (correcting a past answer
  /// in an already-complete session shouldn't feel like finishing it again
  /// and being kicked out).
  Future<void> _submitEdit(int index, String response) async {
    final form = _form;
    if (form == null || _submitting) return;
    final seq = form.sequence;
    if (index < 0 || index >= seq.length) return;
    final step = seq[index];
    setState(() => _submitting = true);
    try {
      await widget.service.submitAnswer(
        bank: form.bank,
        ref: form.ref,
        itemId: step.item.id,
        response: response,
      );
      final refreshed = await widget.service.fetchForm(ref: form.ref);
      if (!mounted) return;
      setState(() {
        _form = refreshed;
        _index = refreshed.firstUnansweredIndex;
        _editingIndex = null;
        _submitting = false;
        _editText.clear();
      });
      _publishFocus();
    } catch (e) {
      if (!mounted) return;
      setState(() => _submitting = false);
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text('Could not save: $e')));
    }
  }

  /// Tells the live voice agent what's currently on screen: the item being
  /// edited, else the next unanswered item, else — once every item is
  /// answered — a generic "reviewing" note, so idle nudges stay suppressed
  /// while the donor is still on this screen even with nothing left to
  /// answer. Cleared entirely in [dispose] instead.
  void _publishFocus() {
    final form = _form;
    if (form == null) return;
    final seq = form.sequence;
    final editing = _editingIndex;
    if (editing != null && editing < seq.length) {
      final item = seq[editing].item;
      _voiceNotifier.publishQuestionnaireFocus(
        ref: form.ref,
        itemId: item.id,
        text: item.text,
      );
      return;
    }
    if (_index < seq.length) {
      final item = seq[_index].item;
      _voiceNotifier.publishQuestionnaireFocus(
        ref: form.ref,
        itemId: item.id,
        text: item.text,
      );
      return;
    }
    _voiceNotifier.publishQuestionnaireFocus(
      ref: form.ref,
      itemId: '',
      text: 'Reviewing their completed self-portrait answers for this session.',
    );
  }

  void _scrollToEndSoon() {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || !_scroll.hasClients) return;
      _scroll.jumpTo(_scroll.position.maxScrollExtent);
    });
  }

  void _onRevealSettled() {
    if (!mounted || _enteringId == null) return;
    setState(() => _enteringId = null);
  }

  @override
  Widget build(BuildContext context) {
    final form = _form;
    return KodamaOnboardingScaffold(
      title: form != null && form.ref.isNotEmpty
          ? friendlyFormTitle(form.ref)
          : 'Self-portrait',
      showCloseButton: widget.showCloseButton,
      body: Builder(builder: _body),
    );
  }

  Widget _body(BuildContext context) {
    if (_loading) return const KodamaLoadingView();
    if (_error != null) {
      return AEmptyState(
        icon: Icons.error_outline,
        message: _error!,
        isError: true,
        actionLabel: 'Retry',
        onAction: _load,
      );
    }
    final form = _form;
    final seq = form?.sequence ?? const [];
    if (seq.isEmpty) {
      return const AEmptyState(
        icon: Icons.eco,
        message: 'This session is complete.',
      );
    }

    final hasCurrent = _index < seq.length;
    final pastCount = hasCurrent ? _index : seq.length;
    // The trailing slot is always rendered: either the current question, or
    // (once every item is answered) a "session complete" note — so a
    // reopened, fully-answered session still reads as a finished transcript
    // rather than trailing off abruptly.
    final itemCount = pastCount + 1;
    // A leading slot carries the answered/total counter — it used to live in
    // the scaffold's header actions, but that collides with the hub's corner
    // tab buttons now occupying the top-right of the screen.
    final showCounter = form != null && form.total > 0;
    final counterOffset = showCounter ? 1 : 0;

    return ListView.builder(
      controller: _scroll,
      padding: const EdgeInsets.fromLTRB(
        ASpacing.lg,
        ASpacing.sm,
        ASpacing.lg,
        ListenButton.overlayClearance,
      ),
      itemCount: itemCount + counterOffset,
      itemBuilder: (context, i) {
        if (showCounter && i == 0) {
          return Padding(
            padding: const EdgeInsets.only(bottom: ASpacing.md),
            child: Text(
              '${form.answered} / ${form.total}',
              style: TextStyle(color: context.aColors.textSecondary),
            ),
          );
        }
        i -= counterOffset;
        final motion = !MediaQuery.disableAnimationsOf(context);
        if (i < pastCount) {
          final id = seq[i].item.id;
          if (i == _editingIndex) {
            return _AnswerReveal(
              key: ValueKey(id),
              motion: motion,
              child: Padding(
                key: ValueKey('edit-$id'),
                padding: const EdgeInsets.symmetric(vertical: ASpacing.sm),
                child: _CurrentQuestion(
                  step: seq[i],
                  isOpen: form!.isOpen,
                  submitting: _submitting,
                  textController: _editText,
                  onSubmitOpen: (v) => _submitEdit(i, v),
                  onSubmitScale: (v) => _submitEdit(i, '$v'),
                  onCancel: _cancelEdit,
                ),
              ),
            );
          }
          return _AnswerReveal(
            key: ValueKey(id),
            motion: motion,
            child: _AnsweredEntry(
              key: ValueKey('answered-$id'),
              step: seq[i],
              onEdit: _submitting ? null : () => _startEdit(i),
            ),
          );
        }
        if (hasCurrent) {
          final id = seq[_index].item.id;
          return _AnswerReveal(
            key: ValueKey(id),
            motion: motion,
            enter: motion && id == _enteringId,
            onSettled: id == _enteringId ? _onRevealSettled : null,
            child: Padding(
              key: ValueKey('current-$id'),
              padding: const EdgeInsets.only(top: ASpacing.md),
              child: _CurrentQuestion(
                step: seq[_index],
                isOpen: form!.isOpen,
                submitting: _submitting,
                textController: _text,
                onSubmitOpen: _submit,
                onSubmitScale: (v) => _submit('$v'),
              ),
            ),
          );
        }
        return const Padding(
          padding: EdgeInsets.only(top: ASpacing.lg),
          child: _SessionCompleteNote(),
        );
      },
    );
  }
}

/// How long a scored card takes to fold into its row, and the next question
/// takes to unfold. Short enough that the next slider is usable quickly.
const _kReveal = Duration(milliseconds: 420);

/// Share of [_kReveal] spent fading. The height stays put until this point
/// so the card dissolves before the gap under the new row closes.
const _kFadePortion = 0.45;

double _revealHeight(double linear) {
  if (linear <= _kFadePortion) return 0;
  final u = (linear - _kFadePortion) / (1 - _kFadePortion);
  return Curves.easeInOutCubic.transform(u.clamp(0.0, 1.0));
}

/// Keeps one transcript slot stable across the card → row swap.
///
/// The list index of a just-scored item doesn't change: it was the question
/// card and is now the compact row. Matching that slot by item id lets this
/// state survive, so the card and the row crossfade in one box whose height
/// eases from one to the other. A question that wasn't on screen before
/// grows in from nothing ([enter]).
class _AnswerReveal extends StatefulWidget {
  const _AnswerReveal({
    super.key,
    required this.child,
    this.motion = true,
    this.enter = false,
    this.onSettled,
  });

  final Widget child;

  /// False when the platform asks for reduced motion. Passed in from a
  /// build method — this state must not look up [MediaQuery] itself
  /// before it has dependencies.
  final bool motion;

  /// Grow [child] in the first time this slot is mounted.
  final bool enter;

  /// Called when an [enter] animation finishes.
  final VoidCallback? onSettled;

  @override
  State<_AnswerReveal> createState() => _AnswerRevealState();
}

class _AnswerRevealState extends State<_AnswerReveal>
    with TickerProviderStateMixin {
  late final AnimationController _enter;
  late final AnimationController _swap;
  late Widget _current;
  Widget? _outgoing;

  @override
  void initState() {
    super.initState();
    _current = widget.child;
    _enter = AnimationController(
      vsync: this,
      duration: _kReveal,
      value: widget.enter ? 0 : 1,
    );
    _swap = AnimationController(vsync: this, duration: _kReveal, value: 1);
    if (widget.enter) _enter.forward();
    _enter.addStatusListener(_onEnterStatus);
    _swap.addStatusListener(_onSwapStatus);
  }

  void _onEnterStatus(AnimationStatus status) {
    if (status != AnimationStatus.completed || !widget.enter || !mounted) {
      return;
    }
    widget.onSettled?.call();
  }

  void _onSwapStatus(AnimationStatus status) {
    if (status != AnimationStatus.completed || _outgoing == null || !mounted) {
      return;
    }
    setState(() => _outgoing = null);
  }

  bool _same(Widget a, Widget b) =>
      a.runtimeType == b.runtimeType && a.key == b.key;

  @override
  void didUpdateWidget(covariant _AnswerReveal oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (_same(oldWidget.child, widget.child)) {
      _current = widget.child;
      return;
    }
    _current = widget.child;
    if (!widget.motion) {
      _outgoing = null;
      return;
    }
    // The outgoing card stays the first child, so its slider state (the
    // score the donor just set) survives the fade.
    _outgoing = oldWidget.child;
    _enter.value = 1;
    _swap.forward(from: 0);
  }

  @override
  void dispose() {
    _enter.removeStatusListener(_onEnterStatus);
    _swap.removeStatusListener(_onSwapStatus);
    _enter.dispose();
    _swap.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (!widget.motion) return widget.child;

    return AnimatedBuilder(
      animation: Listenable.merge([_enter, _swap]),
      builder: (context, _) {
        final outgoing = _outgoing;
        final swapping = outgoing != null;
        final linear = (swapping ? _swap.value : _enter.value).clamp(0.0, 1.0);
        // Fade the card out while its box is still full, then ease the empty
        // space closed. Clipping the slider as the box shrinks is the hitch.
        final fade = (linear / _kFadePortion).clamp(0.0, 1.0);
        final heightT = _revealHeight(linear);

        return _LerpHeight(
          t: heightT,
          children: [
            _layer(
              opacity: swapping ? 1 - fade : (widget.enter ? fade : 1),
              ignore: swapping,
              semantic: !swapping,
              child: outgoing ?? _current,
            ),
            if (swapping)
              _layer(
                opacity: fade,
                ignore: fade < 0.5,
                semantic: true,
                child: _current,
              ),
          ],
        );
      },
    );
  }

  Widget _layer({
    required double opacity,
    required Widget child,
    bool ignore = false,
    bool semantic = true,
  }) {
    final t = opacity.clamp(0.0, 1.0);
    // A full-opacity layer repaints the glyphs every frame and the numbers
    // shimmer. Settled text paints directly.
    Widget layer = t >= 1 ? child : Opacity(opacity: t, child: child);
    if (!semantic || t < 0.5) layer = ExcludeSemantics(child: layer);
    return IgnorePointer(ignoring: ignore || t < 0.5, child: layer);
  }
}

/// Lays its children on top of each other and eases its height from the
/// first child's height to the last child's. One child grows with [t].
class _LerpHeight extends MultiChildRenderObjectWidget {
  const _LerpHeight({required this.t, required super.children});

  /// 0 shows the first child. 1 shows the last child.
  final double t;

  @override
  RenderObject createRenderObject(BuildContext context) {
    return _RenderLerpHeight(t);
  }

  @override
  void updateRenderObject(
    BuildContext context,
    _RenderLerpHeight renderObject,
  ) {
    renderObject.t = t;
  }
}

class _LerpHeightParentData extends ContainerBoxParentData<RenderBox> {}

class _RenderLerpHeight extends RenderBox
    with
        ContainerRenderObjectMixin<RenderBox, _LerpHeightParentData>,
        RenderBoxContainerDefaultsMixin<RenderBox, _LerpHeightParentData> {
  _RenderLerpHeight(this._t);

  double _t;

  double get t => _t;

  set t(double value) {
    final next = value.clamp(0.0, 1.0);
    if (_t == next) return;
    _t = next;
    markNeedsLayout();
  }

  @override
  void setupParentData(RenderBox child) {
    if (child.parentData is! _LerpHeightParentData) {
      child.parentData = _LerpHeightParentData();
    }
  }

  @override
  void performLayout() {
    final childConstraints = constraints.copyWith(
      minHeight: 0,
      maxHeight: double.infinity,
    );
    var index = 0;
    double firstHeight = 0;
    double lastHeight = 0;
    var child = firstChild;
    while (child != null) {
      child.layout(childConstraints, parentUsesSize: true);
      final data = child.parentData! as _LerpHeightParentData;
      data.offset = Offset.zero;
      if (index == 0) firstHeight = child.size.height;
      lastHeight = child.size.height;
      index += 1;
      child = data.nextSibling;
    }
    final height = index <= 1
        ? firstHeight * _t
        : firstHeight + (lastHeight - firstHeight) * _t;
    size = constraints.constrain(Size(constraints.maxWidth, height));
  }

  @override
  void paint(PaintingContext context, Offset offset) {
    if (size.isEmpty) return;
    final child = firstChild;
    final next = child == null
        ? null
        : (child.parentData! as _LerpHeightParentData).nextSibling;
    final clips =
        child != null &&
        (child.size.height > size.height + 0.5 || next != null);
    if (!clips) {
      defaultPaint(context, offset);
      return;
    }
    context.pushClipRect(
      needsCompositing,
      offset,
      Offset.zero & size,
      defaultPaint,
    );
  }

  @override
  bool hitTestChildren(BoxHitTestResult result, {required Offset position}) {
    return defaultHitTestChildren(result, position: position);
  }
}

/// Two lines of the question text. One-line answers sit in the same band
/// as the ones that wrap, so the score column doesn't jump around.
double _rowMinHeight(BuildContext context) {
  final style = DefaultTextStyle.of(context).style;
  final fontSize = style.fontSize ?? 16;
  final line = style.height ?? (24 / 16);
  return fontSize * line * 2;
}

class _AnsweredEntry extends StatelessWidget {
  const _AnsweredEntry({super.key, required this.step, this.onEdit});

  final ({FormItem item, FormScale? scale, String instruction}) step;
  final VoidCallback? onEdit;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final scale = step.scale;
    final response = step.item.response;
    final textTheme = Theme.of(context).textTheme;
    // Gelasio's default digits are old-style, so 1 sits on the x-height
    // while 5 is full height. Lining + tabular figures share one height
    // and one width, so the column of scores lines up.
    const figureFeatures = [
      FontFeature.liningFigures(),
      FontFeature.tabularFigures(),
    ];

    return Padding(
      padding: const EdgeInsets.symmetric(vertical: ASpacing.xs),
      child: APressable(
        onTap: onEdit,
        semanticLabel: 'Edit answer',
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: ASpacing.xs),
          child: ConstrainedBox(
            constraints: BoxConstraints(minHeight: _rowMinHeight(context)),
            child: Row(
              crossAxisAlignment: CrossAxisAlignment.center,
              children: [
                Expanded(
                  child: Text(
                    step.item.text,
                    style: TextStyle(color: colors.textSecondary),
                  ),
                ),
                const SizedBox(width: ASpacing.md),
                scale == null
                    ? Flexible(
                        child: Text(
                          response,
                          textAlign: TextAlign.end,
                          style: TextStyle(color: colors.textSecondary),
                        ),
                      )
                    : Text.rich(
                        TextSpan(
                          text: response,
                          style: textTheme.headlineSmall?.copyWith(
                            color: colors.success,
                            fontWeight: FontWeight.w600,
                            height: 1,
                            fontFeatures: figureFeatures,
                          ),
                          children: [
                            TextSpan(
                              text: ' / ${scale.max}',
                              style: textTheme.titleMedium?.copyWith(
                                color: colors.textTertiary,
                                fontWeight: FontWeight.w500,
                                height: 1,
                                fontFeatures: figureFeatures,
                              ),
                            ),
                          ],
                        ),
                        textAlign: TextAlign.end,
                      ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _CurrentQuestion extends StatelessWidget {
  const _CurrentQuestion({
    required this.step,
    required this.isOpen,
    required this.submitting,
    required this.textController,
    required this.onSubmitOpen,
    required this.onSubmitScale,
    this.onCancel,
  });

  final ({FormItem item, FormScale? scale, String instruction}) step;
  final bool isOpen;
  final bool submitting;
  final TextEditingController textController;
  final ValueChanged<String> onSubmitOpen;
  final ValueChanged<int> onSubmitScale;

  /// Non-null only when this is editing a past answer (see
  /// `_QuestionnaireFormScreenState._startEdit`) — shows a "Cancel" action
  /// so backing out doesn't require submitting a value.
  final VoidCallback? onCancel;

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    final scale = step.scale;

    return ACard.elevated(
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (onCancel != null)
            Align(
              alignment: Alignment.centerRight,
              child: TextButton(
                onPressed: submitting ? null : onCancel,
                child: const Text('Cancel'),
              ),
            ),
          if (step.instruction.isNotEmpty) ...[
            Text(
              step.instruction,
              style: TextStyle(color: colors.textSecondary),
            ),
            const SizedBox(height: ASpacing.sm),
          ],
          Text(
            step.item.text,
            textAlign: TextAlign.center,
            style: Theme.of(context).textTheme.titleLarge,
          ),
          const SizedBox(height: ASpacing.lg),
          if (isOpen || scale == null)
            _OpenField(
              controller: textController,
              submitting: submitting,
              onSubmit: onSubmitOpen,
            )
          else
            ALikertSlider(
              min: scale.min,
              max: scale.max,
              value: step.item.response.isNotEmpty
                  ? int.tryParse(step.item.response)
                  : null,
              minLabel: scale.labels.isNotEmpty ? scale.labels.first : null,
              maxLabel: scale.labels.length > 1 ? scale.labels.last : null,
              enabled: !submitting,
              onChangeEnd: onSubmitScale,
            ),
        ],
      ),
    );
  }
}

class _OpenField extends StatelessWidget {
  const _OpenField({
    required this.controller,
    required this.submitting,
    required this.onSubmit,
  });

  final TextEditingController controller;
  final bool submitting;
  final ValueChanged<String> onSubmit;

  @override
  Widget build(BuildContext context) {
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        TextField(
          controller: controller,
          enabled: !submitting,
          textInputAction: TextInputAction.done,
          decoration: const InputDecoration(hintText: 'Your answer'),
          onSubmitted: (v) {
            if (v.trim().isNotEmpty) onSubmit(v.trim());
          },
        ),
        const SizedBox(height: ASpacing.md),
        AButton(
          label: 'Save',
          loading: submitting,
          onPressed: submitting
              ? null
              : () {
                  final v = controller.text.trim();
                  if (v.isNotEmpty) onSubmit(v);
                },
        ),
      ],
    );
  }
}

class _SessionCompleteNote extends StatelessWidget {
  const _SessionCompleteNote();

  @override
  Widget build(BuildContext context) {
    final colors = context.aColors;
    return Row(
      mainAxisAlignment: MainAxisAlignment.center,
      children: [
        Icon(Icons.eco, size: 18, color: colors.success),
        const SizedBox(width: ASpacing.sm),
        Text(
          'This session is complete.',
          style: TextStyle(color: colors.textTertiary),
        ),
      ],
    );
  }
}
