/// Cheap Dart-side paper tooth, same hash family as [presenceHash].
///
/// Painters sample this for kasure (flying-white gaps) instead of reading
/// the GPU washi texture. [x] and [y] are in arbitrary units — callers
/// scale them to set the grain frequency.
double paperGrain(double x, double y) {
  final ix = x.floor();
  final iy = y.floor();
  final fx = x - ix;
  final fy = y - iy;
  final u = fx * fx * (3 - 2 * fx);
  final v = fy * fy * (3 - 2 * fy);
  final a = _hash(ix, iy);
  final b = _hash(ix + 1, iy);
  final c = _hash(ix, iy + 1);
  final d = _hash(ix + 1, iy + 1);
  return a * (1 - u) * (1 - v) + b * u * (1 - v) + c * (1 - u) * v + d * u * v;
}

double _hash(int x, int y) {
  var h = x * 374761393 + y * 668265263;
  h = (h ^ (h >> 13)) * 1274126177;
  h = h ^ (h >> 16);
  return (h & 0x7fffffff) / 0x7fffffff;
}
