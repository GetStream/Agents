A simulation can name the end user its conversations are held for: `user_id` on `SimulationRequest`, `Simulation` and `SimulationDeclaration` (the generated types already have it), and a `user_id` key in `simulations/*.yaml`. The router puts that user on the simulation's tool calls, so a Dispatch worker's per-customer tool reads it from the tool call context (`user.id` in the `tool_call` frame) as in a session a backend opens for that user. Go reads the key in `agents/folder.go` (`Simulation.UserID`) and sends it in `simulationDeclarationOf` (`agents/config.go`).

Every other server SDK's folder parser refuses the key today, as a key nobody knows. Each needs to read `user_id` as a string and send it on the declaration when it is not empty:

- JS: `SIMULATION_TEXT` in `src/folder.ts`.
- Python: `Simulation` in `plugins/stream/vision_agents/plugins/stream/folder.py`.
- Ruby: `Simulation` and `SIMULATION_STRINGS` in `lib/getstream/vision_agents/folder.rb`.
- Rust: `Simulation`, `simulation()` and `Simulation::declaration` in `src/folder.rs`, which sets `user_id: None` until then.
- PHP: `Folder/Simulation.php` (`STRINGS` and `toDeclaration`).
- .NET: `WrittenSimulation` and `LoadSimulations` in `Folder.cs`.

The fingerprint must stay the Go SDK's. Go writes `user_id` as the last field of a simulation's JSON, after `tags`, and leaves it out when it is empty, so a directory whose simulations name no user keeps the hash it had (`TestASimulationThatNamesNoUserKeepsItsFingerprint` pins one). Python (`_go_json`), Ruby (`go_json`), Rust (`go_json`, serde `skip_serializing_if = "String::is_empty"`), PHP (`Simulation::fingerprint`) and .NET (`GoJson`) each need the same: append `"user_id":"..."` after `tags` only when it is set. JS sends no fingerprint of simulations. The Stream CLI (GetStream/cli, `internal/agentrc`) refuses the key too and fingerprints simulations the same way.
