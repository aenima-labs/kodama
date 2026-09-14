/// Eval-harness events on topic `kodama.session`. The voice client does not
/// consume them; they must not log as "Unhandled data message type".
bool shouldIgnoreDataMessage({String? topic, String? type}) {
  if (topic == 'kodama.session') return true;
  const ignored = {
    'session.ready',
    'turn.started',
    'tool.called',
    'turn.completed',
    'turn.failed',
  };
  return type != null && ignored.contains(type);
}
