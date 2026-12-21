---- MODULE SingleWriterLease ----
EXTENDS Integers, TLC

VARIABLES held, paused, checked, clocks, epochs, current, remoteEpoch, remoteSeq, nextSeq

vars == <<held, paused, checked, clocks, epochs, current, remoteEpoch, remoteSeq, nextSeq>>

Init ==
    /\ held = [w \in {1, 2} |-> w = 1]
    /\ paused = [w \in {1, 2} |-> FALSE]
    /\ checked = [w \in {1, 2} |-> FALSE]
    /\ clocks = [w \in {1, 2} |-> 0]
    /\ epochs = [w \in {1, 2} |-> w]
    /\ current = 1
    /\ remoteEpoch = 0
    /\ remoteSeq = 0
    /\ nextSeq = [w \in {1, 2} |-> 1]

Check(w) ==
    /\ held[w] /\ ~paused[w]
    /\ checked' = [checked EXCEPT ![w] = TRUE]
    /\ UNCHANGED <<held, paused, clocks, epochs, current, remoteEpoch, remoteSeq, nextSeq>>

PauseOrResume(w) ==
    /\ paused' = [paused EXCEPT ![w] = ~@]
    /\ UNCHANGED <<held, checked, clocks, epochs, current, remoteEpoch, remoteSeq, nextSeq>>

Renew(w) ==
    /\ held[w] /\ ~paused[w] /\ clocks[w] < 2
    /\ clocks' = [clocks EXCEPT ![w] = @ + 1]
    /\ UNCHANGED <<held, paused, checked, epochs, current, remoteEpoch, remoteSeq, nextSeq>>

ClockSkew(w) ==
    \E delta \in {-1, 1}:
        /\ clocks[w] + delta \in -1..2
        /\ clocks' = [clocks EXCEPT ![w] = @ + delta]
        /\ UNCHANGED <<held, paused, checked, epochs, current, remoteEpoch, remoteSeq, nextSeq>>

Publish(w) ==
    /\ checked[w] /\ remoteSeq < 3
    /\ LET epoch == epochs[w]
           seq == nextSeq[w]
           accepted == held[w] /\ epoch = epochs[current] /\ seq = remoteSeq + 1
       IN
       /\ checked' = [checked EXCEPT ![w] = FALSE]
       /\ held' = [held EXCEPT ![w] = IF accepted THEN TRUE ELSE IF epoch < epochs[current] \/ seq <= remoteSeq THEN FALSE ELSE @]
       /\ nextSeq' = [nextSeq EXCEPT ![w] = IF accepted THEN @ + 1 ELSE @]
       /\ IF accepted
          THEN /\ remoteEpoch' = epoch /\ remoteSeq' = seq
          ELSE UNCHANGED <<remoteEpoch, remoteSeq>>
       /\ UNCHANGED <<paused, clocks, epochs, current>>

Takeover ==
    /\ current = 1
    /\ current' = 2
    /\ held' = [held EXCEPT ![1] = FALSE, ![2] = TRUE]
    /\ checked' = [checked EXCEPT ![2] = FALSE]
    /\ nextSeq' = [nextSeq EXCEPT ![2] = remoteSeq + 1]
    /\ UNCHANGED <<paused, clocks, epochs, remoteEpoch, remoteSeq>>

Next ==
    \/ \E w \in {1, 2}: Check(w) \/ Publish(w) \/ PauseOrResume(w) \/ Renew(w) \/ ClockSkew(w)
    \/ Takeover

TypeOK ==
    /\ current \in {1, 2}
    /\ remoteEpoch \in 0..2
    /\ remoteSeq \in 0..3
    /\ \A w \in {1, 2}: epochs[w] > 0

NoOldOverwrite == remoteEpoch <= epochs[current]
Monotonic == [][remoteSeq' >= remoteSeq /\ remoteEpoch' >= remoteEpoch]_vars

Spec == Init /\ [][Next]_vars /\ WF_vars(Takeover)
=============================================================================
