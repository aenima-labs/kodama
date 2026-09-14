import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:shared_preferences/shared_preferences.dart';

const _xKey = 'kodama_listen_button_x';
const _yKey = 'kodama_listen_button_y';

/// Normalized top-left of the listen button, 0..1 along each axis.
///
/// `(0, 1)` is the default: against the left edge, near the bottom.
@immutable
class ListenButtonPosition {
  const ListenButtonPosition({this.nx = 0, this.ny = 1});

  final double nx;
  final double ny;

  static const leftBottom = ListenButtonPosition();

  ListenButtonPosition clamp() => ListenButtonPosition(
        nx: nx.clamp(0.0, 1.0),
        ny: ny.clamp(0.0, 1.0),
      );

  @override
  bool operator ==(Object other) =>
      other is ListenButtonPosition && other.nx == nx && other.ny == ny;

  @override
  int get hashCode => Object.hash(nx, ny);
}

class ListenButtonPositionStore {
  const ListenButtonPositionStore();

  Future<ListenButtonPosition> load() async {
    final prefs = await SharedPreferences.getInstance();
    final x = prefs.getDouble(_xKey);
    final y = prefs.getDouble(_yKey);
    if (x == null || y == null) return ListenButtonPosition.leftBottom;
    return ListenButtonPosition(nx: x, ny: y).clamp();
  }

  Future<void> save(ListenButtonPosition position) async {
    final prefs = await SharedPreferences.getInstance();
    final clamped = position.clamp();
    await prefs.setDouble(_xKey, clamped.nx);
    await prefs.setDouble(_yKey, clamped.ny);
  }
}

class ListenButtonPositionNotifier extends Notifier<ListenButtonPosition> {
  static const _store = ListenButtonPositionStore();

  @override
  ListenButtonPosition build() => ListenButtonPosition.leftBottom;

  Future<void> restore() async {
    state = await _store.load();
  }

  Future<void> moveTo(ListenButtonPosition position) async {
    state = position.clamp();
    await _store.save(state);
  }
}

final listenButtonPositionProvider =
    NotifierProvider<ListenButtonPositionNotifier, ListenButtonPosition>(
  ListenButtonPositionNotifier.new,
);
