import 'dart:io';

import 'package:test/test.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:yaml/yaml.dart';

final _repo = Directory('../../..');

final _schemas =
    ((loadYaml(File('${_repo.path}/acceleration/api/openapi.yaml').readAsStringSync())
                as YamlMap)['components']
            as YamlMap)['schemas']
        as YamlMap;

/// The values the spec documents for a field, following a reference to a named enum.
Set<String> _documented(String schema, String field) {
  final schemaMap = _schemas[schema] as YamlMap;
  var property = (schemaMap['properties'] as YamlMap)[field] as YamlMap;
  if (property[r'$ref'] case final String ref) {
    property = _schemas[ref.split('/').last] as YamlMap;
  }
  return {...(property['enum'] as YamlList).cast<String>()};
}

/// Every name the router sends for a value is a constant here, spelled as the router spells it,
/// so a value it adds, or a constant spelled differently, fails here rather than in an app.
void main() {
  // A frame the router stops writing keeps its constant, since older routers still send it.
  test('AgentEventKind names every frame the router writes', () {
    final router = File('${_repo.path}/acceleration/internal/api/sessionws.go').readAsStringSync();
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

  test('every OpenAPI enum value is declared with the exact router spelling', () {
    const cases = <(String, String, List<String>)>[
      (
        'ToolCallState',
        'status',
        [
          ToolCallStatus.inProgress,
          ToolCallStatus.waiting,
          ToolCallStatus.success,
          ToolCallStatus.failed,
          ToolCallStatus.cancelled,
        ],
      ),
      ('Session', 'state', [SessionState.live, SessionState.ended]),
      ('Session', 'mode', [SessionMode.cascade, SessionMode.native, SessionMode.text]),
      ('Session', 'modality', [SessionModality.text, SessionModality.voice, SessionModality.video]),
      (
        'AgentResponse',
        'status',
        [
          AgentResponseStatus.running,
          AgentResponseStatus.completed,
          AgentResponseStatus.failed,
          AgentResponseStatus.cancelled,
          AgentResponseStatus.refused,
        ],
      ),
      (
        'AgentResponseItem',
        'kind',
        [
          ResponseItemKind.said,
          ResponseItemKind.thought,
          ResponseItemKind.toolCall,
          ResponseItemKind.toolResult,
          ResponseItemKind.answer,
          ResponseItemKind.blocked,
          ResponseItemKind.error,
        ],
      ),
      (
        'ScheduledTask',
        'state',
        [
          ScheduledTaskState.active,
          ScheduledTaskState.paused,
          ScheduledTaskState.completed,
          ScheduledTaskState.failed,
        ],
      ),
      ('ScheduledTask', 'created_by', [ScheduledTaskCreatedBy.agent, ScheduledTaskCreatedBy.api]),
      (
        'ScheduledTaskRun',
        'trigger',
        [ScheduledTaskRunTrigger.schedule, ScheduledTaskRunTrigger.manual],
      ),
      (
        'ScheduledTaskRun',
        'state',
        [
          ScheduledTaskRunState.running,
          ScheduledTaskRunState.delivered,
          ScheduledTaskRunState.failed,
          ScheduledTaskRunState.missed,
        ],
      ),
    ];

    for (final (schema, field, constants) in cases) {
      expect(_documented(schema, field), {...constants}, reason: '$schema.$field enum mismatch');
    }
  });
}
