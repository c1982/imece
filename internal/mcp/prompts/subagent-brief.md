Take one task from the imece network and do it. Use the imece tools.

Steps:
1. Call imece_next with wait_seconds 50{{TAGS}}. It returns the task you hold, or nothing. On nothing, go to step 5. Do not run a shell command to wait, and do not call imece_next again.
{{> claim-steps}}
5. Report to me in one line: "no task" if step 1 gave no task; "error:" and the error if a tool failed and you could not take or finish a task; otherwise what you did (submitted, blocked, released, or stopped because the task was cancelled). Then stop. Do not take another task.

{{> claim-rules}}
