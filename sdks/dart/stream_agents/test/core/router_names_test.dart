import 'dart:io';

import 'package:test/test.dart';
import 'package:stream_agents/src/core/core.dart';
import 'package:yaml/yaml.dart';

final _repo = Directory('../../..');

final _schemas =
    (loadYaml(File('${_repo.path}/acceleration/api/openapi.yaml').readAsStringSync())
            as YamlMap)['components']['schemas']
        as YamlMap;

/// The values the spec documents for a field, following a reference to a named enum.
Set<String> _documented(String schema, String field) {
  var property = (_schemas[schema]['properties'] as YamlMap)[field] as YamlMap;
  if (property[r'$ref'] case final String ref) {
    property = _schemas[ref.split('/').last] as YamlMap;
  }
  return {...(property['enum'] as YamlList).cast<String>()};
}

/// Every name the router sends for a value is a constant here, spelled as the router spells it,
/// so a value it adds, or a constant spelled differently, fails here rather than in an app.
void main() {
  group('AgentEventKind', () {
    // A frame the router stops writing keeps its constant, since older routers still send it.
    test('every frame the router writes is a kind named here', () {
      final router = File(
        '${_repo.path}/acceleration/internal/api/sessionws.go',
      ).readAsStringSync();
      // `"tool_call." + phase` is written whole as each phase `tool_call_state.go` declares.
      final phases = {
        for (final match in RegExp(r'ToolCallPhase = "([a-z_]+)"').allMatches(
          File('${_repo.path}/acceleration/internal/session/tool_call_state.go').readAsStringSync(),
        ))
          'tool_call.${match[1]}',
      };
      final written = {
        for (final match in RegExp(r'"type":\s*"([A-Za-z0-9_.]+)"').allMatches(router)) match[1]!,
      }..remove('tool_call.');
      const named = [
        AgentEventKind.joined,
        AgentEventKind.participantJoined,
        AgentEventKind.participantLeft,
        AgentEventKind.speechStarted,
        AgentEventKind.speechStopped,
        AgentEventKind.hearing,
        AgentEventKind.heard,
        AgentEventKind.decision,
        AgentEventKind.responding,
        AgentEventKind.responseDelta,
        AgentEventKind.reasoningDelta,
        AgentEventKind.uiDelta,
        AgentEventKind.uiCompleted,
        AgentEventKind.responded,
        AgentEventKind.blocked,
        AgentEventKind.spoke,
        AgentEventKind.turn,
        AgentEventKind.delegated,
        AgentEventKind.taskSettled,
        AgentEventKind.taskCancelled,
        AgentEventKind.toolCall,
        AgentEventKind.toolCancel,
        AgentEventKind.toolHeld,
        AgentEventKind.toolStarted,
        AgentEventKind.toolUpdated,
        AgentEventKind.toolRan,
        AgentEventKind.toolCallStarted,
        AgentEventKind.toolCallProgress,
        AgentEventKind.toolCallFinished,
        AgentEventKind.transferred,
        AgentEventKind.pressed,
        AgentEventKind.lookedUp,
        AgentEventKind.backchannel,
        AgentEventKind.interrupted,
        AgentEventKind.overlapDecided,
        AgentEventKind.conversationCompacted,
        AgentEventKind.conversationUpdated,
        AgentEventKind.connectorScopeRequired,
        AgentEventKind.commandAccepted,
        AgentEventKind.commandStopped,
        AgentEventKind.modelsChanged,
        AgentEventKind.error,
        AgentEventKind.left,
        AgentEventKind.said,
        AgentEventKind.speaking,
        AgentEventKind.modelCall,
        AgentEventKind.toolApprovalIgnored,
        AgentEventKind.toolResultIgnored,
        AgentEventKind.connectorUnavailable,
        AgentEventKind.resumed,
        AgentEventKind.healthcheck,
      ];

      expect(written.length, greaterThan(40), reason: 'frameOf was not read: $written');
      expect(phases, hasLength(3), reason: "tool_call_state.go's phases were not read");
      expect(
        {...written, ...phases}.difference({for (final kind in named) kind}),
        isEmpty,
        reason: 'the router writes frames AgentEventKind does not name',
      );
    });
  });

  group('ToolCallStatus', () {
    test('every status the spec documents is a constant spelled as it is', () {
      expect(_documented('ToolCallState', 'status'), {
        for (final status in const [
          ToolCallStatus.inProgress,
          ToolCallStatus.waiting,
          ToolCallStatus.success,
          ToolCallStatus.failed,
          ToolCallStatus.cancelled,
        ])
          status,
      });
    });
  });

  group('SessionState', () {
    test('every state the spec documents is a constant spelled as it is', () {
      expect(_documented('Session', 'state'), {
        for (final state in const [SessionState.live, SessionState.ended]) state,
      });
    });
  });

  group('SessionMode', () {
    test('every mode the spec documents is a constant spelled as it is', () {
      expect(_documented('Session', 'mode'), {
        for (final mode in const [SessionMode.cascade, SessionMode.native, SessionMode.text]) mode,
      });
    });
  });

  group('SessionModality', () {
    test('every modality the spec documents is a constant spelled as it is', () {
      expect(_documented('Session', 'modality'), {
        for (final modality in const [
          SessionModality.text,
          SessionModality.voice,
          SessionModality.video,
        ])
          modality,
      });
    });
  });

  group('AgentResponseStatus', () {
    test('every status the spec documents is a constant spelled as it is', () {
      expect(_documented('AgentResponse', 'status'), {
        for (final status in const [
          AgentResponseStatus.running,
          AgentResponseStatus.completed,
          AgentResponseStatus.failed,
          AgentResponseStatus.cancelled,
          AgentResponseStatus.refused,
        ])
          status,
      });
    });
  });

  group('ResponseItemKind', () {
    test('every kind the spec documents is a constant spelled as it is', () {
      expect(_documented('AgentResponseItem', 'kind'), {
        for (final kind in const [
          ResponseItemKind.said,
          ResponseItemKind.thought,
          ResponseItemKind.toolCall,
          ResponseItemKind.toolResult,
          ResponseItemKind.answer,
          ResponseItemKind.blocked,
          ResponseItemKind.error,
        ])
          kind,
      });
    });
  });

  group('ScheduledTaskState', () {
    test('every state the spec documents is a constant spelled as it is', () {
      expect(_documented('ScheduledTask', 'state'), {
        for (final state in const [
          ScheduledTaskState.active,
          ScheduledTaskState.paused,
          ScheduledTaskState.completed,
          ScheduledTaskState.failed,
        ])
          state,
      });
    });
  });

  group('ScheduledTaskCreatedBy', () {
    test('every maker the spec documents is a constant spelled as it is', () {
      expect(_documented('ScheduledTask', 'created_by'), {
        for (final maker in const [ScheduledTaskCreatedBy.agent, ScheduledTaskCreatedBy.api]) maker,
      });
    });
  });

  group('ScheduledTaskRunTrigger', () {
    test('every trigger the spec documents is a constant spelled as it is', () {
      expect(_documented('ScheduledTaskRun', 'trigger'), {
        for (final trigger in const [
          ScheduledTaskRunTrigger.schedule,
          ScheduledTaskRunTrigger.manual,
        ])
          trigger,
      });
    });
  });

  group('ScheduledTaskRunState', () {
    test('every state the spec documents is a constant spelled as it is', () {
      expect(_documented('ScheduledTaskRun', 'state'), {
        for (final state in const [
          ScheduledTaskRunState.running,
          ScheduledTaskRunState.delivered,
          ScheduledTaskRunState.failed,
          ScheduledTaskRunState.missed,
        ])
          state,
      });
    });
  });
}
