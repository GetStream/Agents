import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/rtc/call_phase.dart';

void main() {
  group('CallPhase', () {
    for (final step in CallStep.values.where((step) => step != CallStep.idle)) {
      test('no join starts while ${step.name}', () {
        expect(CallPhase(step: step).join(), isNull);
      });
    }

    test('a join that lost to a leave did not join', () {
      final joining = const CallPhase().join()!;

      expect(joining.leave().joined(joining.generation), isNull);
    });

    test('a join that lost to a leave did not fail either', () {
      final joining = const CallPhase().join()!;

      expect(joining.leave().failed(joining.generation), isNull);
    });

    test('a leave makes a join under way stale', () {
      final joining = const CallPhase().join()!;

      expect(joining.leave().isCurrent(joining.generation), isFalse);
    });

    test('a join that failed can be tried again', () {
      final joining = const CallPhase().join()!;

      expect(joining.failed(joining.generation)!.join(), isNotNull);
    });

    test('a join that joined is on the call', () {
      final joining = const CallPhase().join()!;

      expect(joining.joined(joining.generation)!.step, CallStep.joined);
    });

    test('leaving once ended stays ended', () {
      const ended = CallPhase(step: CallStep.ended);

      expect(ended.leave().step, CallStep.ended);
    });
  });
}
