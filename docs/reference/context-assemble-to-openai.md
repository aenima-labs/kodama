# From `kodama.context.assemble` to `openai.responses`

This is the path that builds one generation request. The span named `kodama.context.assemble` records the structured views collected before rendering. The span named `kodama.context.composed` records the ordered lines written into the request on the first model call. The HTTP span named `openai.responses` records the body that OpenAI receives.

Source of the wire mapping is `google.golang.org/adk/v2@v2.4.0/model/openaimodel/request.go` (`buildOpenAIParams`). Kodama does not build the JSON itself. It fills an ADK `LLMRequest`, and the OpenAI model client turns that into `POST {base}/responses`.

`openai.responses` exists only when the session's LLM provider is `openai`. `HTTPCapture` is installed on that client's transport in `provider.BuildLLM`. Ollama, Anthropic, and Gemini take the same `LLMRequest` and do not open this span.

## Span order

A live turn that reaches the model looks like this. `kodama.context.assemble` ends before the runner starts. `kodama.context.composed` is written inside the before-model callbacks, as a child of ADK's generate span. `openai.responses` is a child of that same generate span, which is a child of `kodama.turn`.

```text
kodama.session
└── kodama.turn
    ├── kodama.guardrail.input          ends before assemble; a skip never reaches assemble
    ├── kodama.context.assemble         input = JSON of promptctx.Turn; output = null
    └── generate_content {model}        ADK StartGenerateContentSpan
        ├── kodama.context.composed     input = lines (system, history, working memory, user) and tools
        └── openai.responses            input = instructions, input, tools
```

`kodama.context.composed` is the span the admin desk renders as the request. Each line has a role, a body, and a badge: the prompt name on the system line, `history` on kept contents, `working memory` on the YAML block, and the turn kind (`live` when unset) on the user message. The working-memory line is that YAML body plus a `sources` list. Each row has `slot`, `field`, and `source`, and when a read was capped, `chars`, `cap`, and `kept`. `note` carries a missing page, a display name, or whether a form item was read. Brief rows name the branch (`donor` or `listener`), the page path or the recap query, and the assembler result `N kept of M`. Control rows name the skip (`role is <role>`, `onboarding engine is nil`, `no frontier`) or the frontier node id and type. When history trim drops contents, the first history line's note is `dropped N oldest`. A sealed follow-up model call in the same run does not open this span again.

The desk badges `openai.responses` input items in place. Text that starts with `# kodama-working-memory` is `working memory`. The last user message is `this turn`. Earlier user and assistant messages are `history`. `instructions` stays the system line. Function calls, function outputs, and reasoning keep their own badges.

`telemetry.Observe` starts `kodama.context.assemble` only when the instrument namespace `context.assemble` is on. When it is off, `collectTurn` still builds the `Turn` and the model still runs; the span and its JSON copy are skipped. `kodama.context.composed` uses that same namespace.

`HTTPCapture` starts `openai.responses` only for `POST` paths ending in `/responses` or `/chat/completions`, and only when the namespace `openai.http` is on. The span input keeps `instructions`, `input`, and `tools` from the request JSON. The span output keeps the response `output` array, except on `text/event-stream` bodies, which are not copied.

## Who calls assemble

`VoiceSession.collectTurn` is the only production caller. It opens the span, then returns `promptctx.NewMaterialize(turn)`.

| Caller | `Turn.Kind` | User text passed in |
|---|---|---|
| `respondToTurn` | `live` (`""` is treated the same) | the finished utterance |
| `speakFirst` → `runSyntheticTurn` | `speak_first` | `""` |
| `sendIdleNudge` → `runSyntheticTurn` | `idle_nudge` | `""` |
| `sendMediaNudge` → `runSyntheticTurn` | `media_nudge` | `""` |

`respondToTurn` is reached from `processTurn` (voice, after STT and the addressing and end-of-turn gates) and from `handleUserText` (typed or HTTP turns). Those gates run their own classifier model calls. Those calls do not go through `collectTurn`.

`loadSystemPrompt` runs once in `VoiceSession.Run`, before any turn. It reads the presence role file into `vs.systemSource`. Assemble copies that value onto the `Turn`. It does not read the file again.

## Call list

Names are the functions that run while the span is open, then the functions that run after it, in order, until the POST.

### Inside the span

`VoiceSession.collectTurn`

1. `telemetry.Observe(ctx, "kodama.context.assemble", "context.assemble", fn)`
2. `Handler.PresenceDisplayName(ctx, presenceID)` when a handler is wired. A non-empty name overwrites `vs.donorName`.
3. `VoiceSession.sessionContext` → `SessionHandler.BuildSessionContext`. Fills `tools.SessionContext` with presence, listener, session, role, embedder, conversation store, page store, onboarding engine, memorome root.
4. `collectTurnViews(ctx, sc, promptctx.Request{...})`
   - `collectBrief`
     - `readPage` → `MemoromePages.Get(ctx, presenceID, path)` for each compiled page below. `ErrPageNotFound`, a nil store, and a nil page become `""`. Any other error fails the turn.
     - Donor: `recentDonationRecap` → `Conversations.RecentByPresence(ctx, presenceID, "donation", 6)` → `summarizeTurns`.
     - Listener with a listener id: `recentListenerRecap` → `Conversations.Recent(ctx, listenerID, presenceID, 6)` → `summarizeTurns`.
   - `onboardingContribution.collect`
     - Returns an empty `OnboardingView` when role is not `donor` or the engine is nil. Client-focus fields are still copied when the role is donor.
     - `Engine.Frontier(ctx, presenceID)` → `ensureInitialized`, `facts.GetFacts`, `computeFrontier`.
     - `Node.SimpleSuccessFact` when the top node has one.
     - `Definition.ProfileFacts` then `knownFactViews` (keys sorted).
     - For `type == "form"`: `Engine.NextUnansweredItem(ctx, presenceID, bank, ref)` → `nextItemView`.
5. After `collectTurnViews` returns, the closure sets `turn.Kind`, `turn.UserText`, and `turn.System` (`vs.systemSource`).
6. On success, `AttachIO` JSON-encodes the `Turn` as the span input. The output argument is `nil`. An error from the closure ends the span with no input attached.

`promptctx.NewMaterialize` runs after the span ends. It stores the `Turn` for the before-model callbacks.

### After the span, before the HTTP call

`RunTextTurn`

1. `promptctx.RenderUser(mat.Turn())` replaces `TextTurnParams.UserText`.
   - `live`: returns `Turn.UserText`.
   - `speak_first`: `speak_first.tmpl` with `Turn.Onboarding`.
   - `idle_nudge`: `idle_nudge.tmpl`.
   - `media_nudge`: `media_nudge.tmpl`.
2. `tools.WithSessionContext`, `promptctx.WithMaterialize`, `WithTurnRecorder`, `WithPromptRef`.
3. `genai.NewContentFromText(userText, genai.RoleUser)`.
4. `Runner.Run(agentCtx, "recipient", sessionKey, userContent, RunConfig{})`.
   - Donor sessions use the interviewer runner (`AppName` `kodama-donor`). Other roles use the friend runner (`AppName` `kodama-listener`).
   - Speak-first uses `sessionID` as the ADK session key, so the greeting stays in the live history. Idle and media nudges use `sessionID + "-idle_nudge"` and `sessionID + "-media_nudge"`.

ADK, inside that run, before each model call (`internal/llminternal`):

1. Request processors rebuild `LLMRequest.Contents` from the in-memory session events (`buildContentsDefault`) and append the new user content. The agent `Instruction` is `""`, so `appendInstructions` adds nothing.
2. `toolPreprocess` writes the runner's function declarations onto `req.Config.Tools`.
3. `StartGenerateContentSpan` opens `generate_content {modelName}`.
4. Before-model callbacks, in this order (`SessionHandler.buildRunnerSet`):
   1. `injectSystemInstructionCallback` → `injectSystemInstruction`
   2. `trimHistoryBeforeModelCallback`
   3. `injectWorkingMemoryCallback`
      - `promptctx.RenderWorkingMemory`
      - `injectWorkingMemory`
      - `Materialize.Seal`

`RenderWorkingMemory`

1. `execTemplate("session_brief.tmpl", turn.Brief)`
2. `execTemplate("onboarding_state.tmpl", turn.Onboarding)`
3. `Assembler.Assemble` with two `textContribution` values
4. `FormatWorkingMemory` → YAML prefixed with `# kodama-working-memory`

OpenAI client, inside `GenerateContent`:

1. `instrumentedLLM.GenerateContent` writes provider, temperature, tool names, and prompt name/version onto the current span. It does not copy prompt bodies.
2. `temperatureLLM.GenerateContent` sets `req.Config.Temperature` when the request has none.
3. `buildOpenAIParams` → `convertContents`, `applyGenerationConfig`, `convertTools`.
4. HTTP `POST /v1/responses` (base URL from `openaiLLMBaseURL`).
5. `HTTPCapture.RoundTrip` opens `openai.responses` around that POST.

## Sequence

```mermaid
sequenceDiagram
    participant VS as VoiceSession
    participant Obs as telemetry.Observe
    participant Views as collectTurnViews
    participant Brief as collectBrief
    participant Pages as MemoromePages
    participant Conv as Conversations
    participant Onb as onboardingContribution
    participant Eng as onboarding.Engine
    participant Run as RunTextTurn
    participant ADK as adk runner
    participant CB as before-model callbacks
    participant RWM as RenderWorkingMemory
    participant OAI as openaimodel.buildOpenAIParams
    participant HTTP as POST /responses

    VS->>Obs: kodama.context.assemble
    Obs->>VS: PresenceDisplayName
    VS->>Views: Request
    Views->>Brief: role, donorName
    Brief->>Pages: Get identity / current / life-overview or kodama current
    Brief->>Conv: RecentByPresence or Recent, k=6
    Brief-->>Views: BriefView
    Views->>Onb: collect
    Onb->>Eng: Frontier
    Onb->>Eng: NextUnansweredItem when type=form
    Onb-->>Views: OnboardingView
    Views-->>Obs: Turn
    Obs-->>VS: span input = Turn JSON
    VS->>VS: NewMaterialize

    VS->>Run: Mat
    Run->>Run: RenderUser
    Run->>ADK: Runner.Run(user content)
    ADK->>ADK: session history into LLMRequest.Contents
    ADK->>ADK: tool declarations onto Config.Tools
    ADK->>ADK: span generate_content {model}
    ADK->>CB: injectSystemInstruction
    Note over CB: Turn.System.Text to Config.SystemInstruction
    ADK->>CB: trimHistory
    ADK->>CB: injectWorkingMemory
    CB->>RWM: session_brief.tmpl + onboarding_state.tmpl + Assemble
    RWM-->>CB: "# kodama-working-memory" YAML
    CB->>CB: insert YAML user content before last user text, then Seal
    ADK->>OAI: LLMRequest
    OAI->>HTTP: instructions, input, tools, temperature
    HTTP-->>HTTP: span openai.responses
```

A tool call continues the same `Runner.Run`. ADK appends the function call and the function response to the session, then builds a new `LLMRequest` and calls the model again. `Materialize.Seal` already ran, so both inject callbacks return without writing. That follow-up POST has session history and tool declarations. It does not have `instructions` from the role file, and it does not have a new working-memory block. The block from the first call was written onto that request only. It is not a session event, so `buildContentsDefault` does not replay it.

## Structures

### `promptctx.Request`

Built in `collectTurn`. This is the collector input. It is not sent to OpenAI.

| Field | Source on `VoiceSession` | Consumer |
|---|---|---|
| `Role` | `vs.role` | donor vs listener branch in `collectBrief`; onboarding collect returns empty unless `"donor"` |
| `TurnText` | argument `userText` | copied to `Turn.UserText` inside `collectTurnViews`, then set again by the closure |
| `ConversationID` | `vs.sessionID` | stored on the request; brief and onboarding do not read it |
| `PresenceID` | `vs.presenceID` | page reads and `Engine.Frontier` use `SessionContext.PresenceID`, which is the same id |
| `ListenerID` | `vs.listenerID` | listener recap uses `SessionContext.ListenerID` |
| `DonorName` | `vs.donorName` after `PresenceDisplayName` | `BriefView.DonorName` |
| `DeliveredNodeID` | `vs.onboardingSpokenNodeID` | `OnboardingView.AlreadyCovered` when it equals `Frontier.Top.ID` |
| `ClientFocusActive` | `vs.clientFocus.Active` | focus lines in `onboarding_state.tmpl` |
| `ClientFocusKind` | `vs.clientFocus.Kind` | `"media"` vs questionnaire focus copy |
| `ClientFocusText` | `vs.clientFocus.Text` | quoted in the focus line |
| `ClientFocusAnalysis` | `vs.clientFocus.Analysis` | quoted as draft understanding on media focus |

`onboardingSpokenNodeID` is written by `noteOnboardingSpeech` after a donor reply, from the frontier top at that moment. The next turn's assemble reads it.

### `promptctx.Turn`

This is the span input of `kodama.context.assemble`. JSON field names follow the struct's default encoding (exported names). `System` encodes as an empty object because `SystemSource.body` is unexported. The role-file text is not in the assemble span. It is on the later HTTP span, in `instructions`.

| Field | Set by | Lands in the POST |
|---|---|---|
| `Kind` | closure in `collectTurn` | selects `RenderUser`. The rendered string is the last user `input_text` item. `Kind` itself is not a JSON field on the wire. |
| `Role` | `collectTurnViews` from `Request.Role` | already consumed while building `Brief` and `Onboarding` |
| `UserText` | closure, same string as `Request.TurnText` | `RenderUser` for a live turn. Synthetic kinds ignore it and use a template. |
| `System` | `vs.systemSource` from `loadSystemPrompt` | `injectSystemInstruction` copies `System.Text()` onto `Config.SystemInstruction`. `flattenContentText` joins parts with newlines into `instructions`. |
| `Brief` | `collectBrief` | `session_brief.tmpl`, then YAML key `brief` |
| `Onboarding` | `onboardingContribution.collect` | `onboarding_state.tmpl`, then YAML key `control`. Also the data for `speak_first.tmpl`. |

### `promptctx.SystemSource`

`prompts.NameForRole`: donor loads `interviewer`, every other role loads `friend`. `prompts.Read` reads that file from the presence memorome. `PromptRef` (`name`, catalog version, part `system`) is attached to the run context and copied onto the generate span as `kodama.prompt.name` and `kodama.prompt.version`. The bytes go only to `instructions`.

`injectSystemInstruction` writes only when the materialize is present and not sealed, the body is non-empty, and `Config.SystemInstruction` is still nil. The content role passed to `genai.NewContentFromText` is `user`. OpenAI does not use that role for `instructions`. `flattenContentText` takes the text parts only.

### `promptctx.BriefView`

`collectBrief` sets `Present: true` on every successful collect. `session_brief.tmpl` emits nothing when `Present` is false, so a successful collect always starts from the "SESSION BRIEFING" header, then includes only the branches whose fields are non-empty.

Donor (`Role == "donor"`):

| Field | Read | Template |
|---|---|---|
| `Donor` | `true` | selects the interviewer branch |
| `DonorName` | presence display name | "You are interviewing {name}." |
| `Identity` | `compiled/voice/identity.md` | "Identity (recorded, verified)", template cap 400 characters |
| `Current` | `compiled/synthesis/current.md` | "What you already know about them", cap 900 |
| `LifeOverview` | `compiled/synthesis/life-overview.md` | same heading, only when `Current` is empty, cap 900 |
| `Recap` | last 6 donation turns for the presence | "Last time, they told you about", cap 400 |

When `Current` and `LifeOverview` are both empty, the template says this looks like a first session.

Listener:

| Field | Read | Template |
|---|---|---|
| `Donor` | `false` | friend branch |
| `DonorName` | presence display name | "You are speaking about {name}, who you knew well." |
| `Current` | `compiled/synthesis/current.md` | "What you can ground claims in", cap 900 |
| `KodamaCurrent` | `compiled/kodama/synthesis/current.md` (`memorome.KodamaCurrentMD`) | "What you remember from conversations", cap 900 |
| `HasListener` | `SessionContext.ListenerID != ""` | gates the recap lines |
| `Recap` | last 6 turns for that listener and presence | "Last time, this listener told you", cap 400. Empty recap with a listener id says this is a first meeting. |

`Identity` and `LifeOverview` stay empty on the listener path. `KodamaCurrent` and `HasListener` stay empty on the donor path.

`summarizeTurns` drops turns whose role is `agent`, trims `ContentText`, reverses the remainder into chronological order (the store returns most-recent-first), joins with ` / `, and cuts the join to 400 characters in `tools.TruncateExcerpt`. The template may cut `Recap` to 400 again.

The rendered briefing string is the `brief` value in the working-memory YAML. That YAML is one user message. It is not `instructions`.

### `promptctx.OnboardingView`

Empty view (listener, or donor with a nil engine): the template emits nothing unless `ClientFocusActive` is set, which the collector only copies for donors. An empty string is dropped by the assembler. The YAML then has no `control` key.

When `Engine.Frontier` returns `ok == false` (graph finished), `HasFrontier` stays false. Client-focus fields are still filled. The template emits only the focus block when focus is active.

| Field | Source | Where it appears in `onboarding_state.tmpl` |
|---|---|---|
| `HasFrontier` | `ok` from `Frontier` | wraps the "ONBOARDING STATE" block |
| `AlreadyCovered` | `DeliveredNodeID != "" && DeliveredNodeID == Top.ID` | chooses the `covered` template instead of `advance` |
| `NodeID` | `Frontier.Top.ID` | `node_id` line; quoted in tool instructions |
| `Type` | `Top.Type` (`say`, `ask`, `form`, `checkpoint`, `end`) | which advance/covered sentences |
| `Bank` | `Top.Bank` | form sentences (`instrument` vs other) |
| `Ref` | `Top.Ref` | form sentences |
| `Goal` | `Top.Goal`, trimmed | "Current step goal", omitted when already covered, and omitted for an instrument form or an active media focus |
| `Records` | `Top.Records` | `onboarding_record` key list |
| `MustCover` | `Top.MustCover`, each string trimmed | "Should naturally touch on", joined with `; ` |
| `Skippable` | `Top.Skippable` | skip sentence naming `onboarding_skip_node` |
| `SimpleSuccessFact` | `Node.SimpleSuccessFact` when the success predicate is a single `is_set` | advance sentence says completing the node records that fact |
| `OnRequest` | `Frontier.OnRequest` nodes not already on the stack | "If the donor asks" list. Each goal is template-capped at 80 characters. |
| `ClientFocusActive`, `Kind`, `Text`, `Analysis` | `Request` client-focus fields | `focus` template. `media` pauses the step and quotes analysis and the donor note. Any other kind quotes the on-screen question and tells the model to stay silent. |
| `NextItem` | `NextUnansweredItem` when `Top.Type == "form"` and an item exists | "Next item" block, and only when the bank is not `instrument` and focus is inactive |
| `Known` | profile facts with a non-empty value, keys sorted | `known:` lines of `key: value` |

`Frontier.Section` and `Frontier.Stack` are not copied onto the view.

`NextItemView`:

| Field | Source | Template |
|---|---|---|
| `ItemID` | `PromptItem.ItemID` | `item_id` |
| `Text` | `PromptItem.Text` | the item sentence |
| `Instruction` | `PromptItem.Instruction` | "Instruction:" line when non-empty |
| `ResponseType` | `PromptItem.ResponseType` | `open` → free text. Otherwise, if `HasScale`, map onto the integer scale. |
| `HasScale`, `ScaleMin`, `ScaleMax`, `ScaleLabels` | `PromptItem.Scale` | scale range and the first and last labels |

`FactView.Key` / `FactView.Value` are the profile subset of `onboarding.Facts` (`map[string]string`).

`OnRequestView.ID` / `Goal` come from each on-request `Node`.

The rendered control string is the `control` value in the working-memory YAML, in the same user message as `brief`.

### Working-memory document

`Assembler` budget is 3200 characters. The YAML envelope is not charged against that number.

| Contribution | Slot | Priority | Reserved floor | Template |
|---|---|---|---|---|
| `session_brief` | `brief` | 100 | 600 | `session_brief.tmpl` |
| `onboarding_state` | `control` | 90 | 1200 | `onboarding_state.tmpl` |

Reservation runs first, higher priority first. After both floors, the shared remainder is 1400. Each contribution then receives an equal share of what is still shared, so the first render budgets are 1300 (`brief`) and 1900 (`control`) when both floors fit. A contribution that renders shorter returns the unused characters to the pool for the one that follows. `textContribution.Render` cuts with `truncateExcerpt` (last space past the midpoint, otherwise a hard cut, then `...`).

`FormatWorkingMemory` marshals `workingMemoryDoc`. Empty slots are omitted (`yaml:",omitempty"`). The document the model sees is:

```yaml
# kodama-working-memory
brief: |
  SESSION BRIEFING ...
control: |
  ONBOARDING STATE ...
```

`now`, `episodic`, `semantic`, `implied`, and `topics` are fields on `workingMemoryDoc`. Nothing in this path fills them.

`injectWorkingMemory` inserts that string as a new `genai.Content` with role `user`, immediately before the last user content that has text. If the request already contains a content whose text starts with `# kodama-working-memory`, it does not insert another. An empty render inserts nothing.

`trimHistoryBeforeModelCallback` runs before that insert. On the first model call of the run the working-memory content is not in the slice yet, so the trim budget does not include it. The callback keeps any content that already matches the sentinel, drops oldest history first, and always keeps the last content. The ceiling is 24000 characters minus the system instruction, the last content, pinned working-memory contents, and a 2000-character output reserve.

### User message

`RenderUser` output is the content passed to `Runner.Run`. ADK appends it as the latest user event.

| Kind | Template data | Text |
|---|---|---|
| `live` | none | `Turn.UserText`, the utterance |
| `speak_first` | `OnboardingView` | greeting instruction. With a frontier, the opening is the current step's goal. Without one, one or two sentences. |
| `idle_nudge` | none | one-sentence prompt after silence |
| `media_nudge` | none | one short question about uningested photos or videos, using the working memory |

Speak-first and media-nudge text tell the model to use "the working memory above". That refers to the user message inserted in front of this one.

### What `POST /responses` contains

`buildOpenAIParams` writes:

| Wire field | Taken from |
|---|---|
| `model` | request model, else the client model name (`OpenAIModel`, default `gpt-5.6-luna` when unset) |
| `instructions` | `Config.SystemInstruction` text. Present on the first model call of the run when the role file is non-empty. |
| `input` | `convertContents(req.Contents)` |
| `tools` | function declarations from the runner |
| `temperature` | `temperatureLLM`, when non-zero and the request has no temperature yet |
| `max_output_tokens`, `top_p`, `reasoning`, `tool_choice`, JSON schema | only if ADK or a caller set the matching `GenerateContentConfig` fields. The interviewer and friend runners do not set them in `buildRunnerSet`. |

`input` item order follows `Contents` order.

| `genai.Content` | Responses item |
|---|---|
| role `user` (or empty), text parts | `{ "type": "message", "role": "user", "content": [{ "type": "input_text", "text": "..." }] }` |
| role `model`, text parts | assistant output message, content type `output_text` |
| role `system` or `developer` | easy input message with that role. This path does not produce those roles. The role file is `instructions`, not an input item. |
| `FunctionCall` | `function_call` with `name`, `call_id`, `arguments` JSON |
| `FunctionResponse` | `function_call_output` with `call_id` and `output` JSON |

Blank text parts are dropped. Several text parts inside one content become several content parts of one message.

On the first model call of a live turn, after history trim and injection, `input` is:

1. Older user and assistant messages from the ADK in-memory session for this app, user key `recipient`, and session key.
2. Prior function calls and function responses from that session, in place.
3. The working-memory user message (`# kodama-working-memory` plus YAML `brief` and, for a donor frontier or client focus, `control`).
4. The current user message (`RenderUser` text).

`instructions` sits beside `input`, not inside it.

Tool declarations on that same POST, from `SessionHandler` tool lists:

| Runner | Tools |
|---|---|
| Interviewer (donor) | `memorome_search`, `memorome_read`, `memorome_list`, `onboarding_record`, `onboarding_complete_node`, `onboarding_skip_node`, `onboarding_answer` |
| Friend (listener) | `memorome_search`, `memorome_read`, `memorome_list`, `recall_listener`, `recent_turns`, `cite`, `abstain` |

`convertTools` sends each declaration as a function tool (`name`, `description`, parameters schema). Tool results come back as later `function_call_output` items on the next POST of the same run. They are not part of assemble.

### Field that never reaches the generation body

| Value | Where it stops |
|---|---|
| `Turn` JSON on `kodama.context.assemble` | span input only |
| `SystemSource` inside that JSON | unexported body, so the assemble span does not contain the role file |
| `Request.ConversationID`, `TurnSeq` | unused by these two collectors |
| `Frontier.Section`, `Frontier.Stack` | not copied to `OnboardingView` |
| Page paths | the page body is what the template prints |
| Turn ids, gate results, provenance | guardrail and turn spans, after or beside this path |
| Classifier prompts | separate `GenerateContent` on `Classifier`, before `collectTurn` |

## Budgets that can cut text before the POST

Cuts happen in this order. A later cut sees the earlier result.

1. `summarizeTurns` cuts the joined recap to 400 characters before it is stored on `BriefView.Recap`.
2. `session_brief.tmpl` cuts `Identity` at 400, `Current` or `LifeOverview` or `KodamaCurrent` at 900, and `Recap` at 400.
3. `onboarding_state.tmpl` cuts each on-request goal at 80. Other onboarding fields are not cut in the template.
4. `Assembler` cuts each rendered slot to that contribution's budget (`truncateExcerpt`).
5. `trimHistoryBeforeModelCallback` drops whole oldest history contents when the request exceeds 24000 characters minus reserves. It does not slice the working-memory string or the role file. It can drop them only by the accounting: the role file counts as system characters, and the current user message is never dropped. The working-memory block is inserted after this callback on the first call.

Template cuts and the assembler cut are character cuts with a word-boundary preference inside `truncateExcerpt` (the template `truncate` func is the same helper). They keep the start of the string.
