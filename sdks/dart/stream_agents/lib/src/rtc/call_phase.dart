/// The steps of a voice session's call, in [CallPhase.step].
enum CallStep { idle, joining, joined, leaving, ended }

/// Where a voice session is with its call: joining it, on it, leaving it, or done with it.
///
/// Joining awaits Stream Video several times, and a leave or a second join can arrive at any of
/// those awaits. So what each may do is decided here, as a value. [generation] goes up with
/// every leave: a join that finds it moved on since it started lost to a leave, and leaves what
/// it joined rather than publishing it.
final class CallPhase {
  const CallPhase({this.step = CallStep.idle, this.generation = 0});

  final CallStep step;
  final int generation;

  /// A join starting, or null while another is under way, once the call is joined, and after a
  /// leave: a voice session that left stays left.
  CallPhase? join() => step == CallStep.idle ? _to(CallStep.joining) : null;

  /// Whether nothing has left since [generation].
  bool isCurrent(int generation) => this.generation == generation;

  /// The join started in [generation] joined, or null when a leave came first and what it
  /// joined is to be left again.
  CallPhase? joined(int generation) =>
      step == CallStep.joining && isCurrent(generation) ? _to(CallStep.joined) : null;

  /// The join started in [generation] failed, and can be tried again; or null when a leave came
  /// first, and the failure is nobody's to hear.
  CallPhase? failed(int generation) =>
      step == CallStep.joining && isCurrent(generation) ? _to(CallStep.idle) : null;

  /// A leave starting, whatever was under way, which loses to it.
  CallPhase leave() => CallPhase(
    step: step == CallStep.ended ? CallStep.ended : CallStep.leaving,
    generation: generation + 1,
  );

  /// A leave done.
  CallPhase left() => _to(CallStep.ended);

  CallPhase _to(CallStep step) => CallPhase(step: step, generation: generation);
}
