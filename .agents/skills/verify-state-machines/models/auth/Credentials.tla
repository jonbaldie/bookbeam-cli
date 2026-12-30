-------------------------- MODULE Credentials --------------------------
CONSTANT Mutation
VARIABLES sameHost, phase, memory, disk, override, client, writeValue, privateTemp, saveOK
vars == <<sameHost, phase, memory, disk, override, client, writeValue, privateTemp, saveOK>>
Init == /\ sameHost \in BOOLEAN /\ phase = "Loaded" /\ memory = "old" /\ disk = "old"
        /\ override \in {"none", "env", "flag"} /\ client = IF override # "none" THEN override ELSE IF sameHost \/ Mutation = 4 THEN "old" ELSE "empty"
        /\ writeValue = "none" /\ privateTemp = FALSE /\ saveOK = FALSE
Store == /\ phase = "Loaded" /\ writeValue' \in {"empty", "new"}
         /\ memory' = IF Mutation = 3 THEN writeValue' ELSE memory
         /\ phase' = IF ~sameHost /\ writeValue' = "new" /\ Mutation # 5 THEN "Save failed" ELSE "Create parent"
         /\ UNCHANGED <<sameHost, disk, override, client, privateTemp, saveOK>>
Mkdir == /\ phase = "Create parent" /\ phase' = "Marshal candidate"
         /\ UNCHANGED <<sameHost, memory, disk, override, client, writeValue, privateTemp, saveOK>>
Marshal == /\ phase = "Marshal candidate" /\ phase' = "Create temporary"
           /\ UNCHANGED <<sameHost, memory, disk, override, client, writeValue, privateTemp, saveOK>>
Create == /\ phase = "Create temporary" /\ phase' = "Write temporary" /\ privateTemp' = (Mutation # 2)
          /\ UNCHANGED <<sameHost, memory, disk, override, client, writeValue, saveOK>>
Write == /\ phase = "Write temporary" /\ phase' = "Close temporary"
         /\ UNCHANGED <<sameHost, memory, disk, override, client, writeValue, privateTemp, saveOK>>
Close == /\ phase = "Close temporary" /\ phase' = "Rename temporary"
         /\ UNCHANGED <<sameHost, memory, disk, override, client, writeValue, privateTemp, saveOK>>
Rename == /\ phase = "Rename temporary" /\ phase' = "Commit memory"
          /\ disk' = IF Mutation = 1 /\ override # "none" THEN override ELSE writeValue
          /\ UNCHANGED <<sameHost, memory, override, client, writeValue, privateTemp, saveOK>>
Commit == /\ phase = "Commit memory" /\ phase' = "Saved" /\ saveOK' = TRUE /\ memory' = writeValue
          /\ UNCHANGED <<sameHost, disk, override, client, writeValue, privateTemp>>
Fail == /\ phase \in {"Create parent", "Create temporary", "Write temporary", "Close temporary", "Rename temporary"}
        /\ phase' = "Save failed" /\ UNCHANGED <<sameHost, memory, disk, override, client, writeValue, privateTemp, saveOK>>
Done == /\ phase \in {"Saved", "Save failed"} /\ UNCHANGED vars
Next == Store \/ Mkdir \/ Marshal \/ Create \/ Write \/ Close \/ Rename \/ Commit \/ Fail \/ Done
Spec == Init /\ [][Next]_vars
HostBoundRead == ~sameHost /\ override = "none" => client = "empty"
HostBoundSave == ~sameHost => disk # "new"
OverridesNeverPersisted == saveOK => disk = writeValue
PermissionsBeforeWrite == phase = "Write temporary" => privateTemp
FailedSaveIsAtomic == phase = "Save failed" => (memory = "old" /\ disk = "old")
LogoutClearsEffectiveToken == (phase = "Saved" /\ memory = "empty") => override = "none"
ClientMatchesSettings == phase = "Saved" => client = (IF override = "none" THEN memory ELSE override)
====================================================================
