---- MODULE AgentLifecycle ----
EXTENDS Integers

VARIABLES status, seq, stopping

vars == <<status, seq, stopping>>

Statuses == {"planning", "awaiting_plan_confirm", "running", "waiting_human", "completed", "failed", "canceled", "rejected", "interrupted"}
Terminal == {"completed", "failed", "canceled", "rejected", "interrupted"}

Allowed(from, to) ==
    \/ from = "planning" /\ to \in {"awaiting_plan_confirm", "running", "failed", "canceled", "interrupted"}
    \/ from = "awaiting_plan_confirm" /\ to \in {"running", "rejected", "failed", "canceled", "interrupted"}
    \/ from = "running" /\ to \in {"awaiting_plan_confirm", "waiting_human", "completed", "failed", "canceled", "interrupted"}
    \/ from = "waiting_human" /\ to \in {"awaiting_plan_confirm", "running", "completed", "failed", "canceled", "interrupted"}

Init == status = "planning" /\ seq = 0 /\ stopping = FALSE

Transition ==
    \E target \in Statuses:
        /\ ~stopping /\ seq < 4 /\ Allowed(status, target)
        /\ status' = target /\ seq' = seq + 1 /\ stopping' = stopping

BeginShutdown ==
    /\ ~stopping
    /\ stopping' = TRUE
    /\ IF status \in {"planning", "running"}
       THEN status' = "canceled" /\ seq' = seq + 1
       ELSE UNCHANGED <<status, seq>>

Next == Transition \/ BeginShutdown

TypeOK == status \in Statuses /\ seq \in 0..5
SeqMonotonic == [][seq' >= seq]_vars
TerminalAbsorption == [][status \in Terminal => status' = status]_vars
ShutdownPreservesWaiting ==
    [][BeginShutdown /\ status \in {"waiting_human", "awaiting_plan_confirm"} => status' = status /\ seq' = seq]_vars

Spec == Init /\ [][Next]_vars /\ WF_vars(BeginShutdown)
=============================================================================
