# QA

Nachweis je Abnahmefall aus `LASTENHEFT.md`, Abschnitt 8. Tests laufen mit
`go test ./...` und in der CI. Wer einen Fall oder Test ändert, ändert die
Zeile hier.

| Fall | Nachweis |
|---|---|
| Sommerzeit März, Termin 02:30 | `plan`: `TestDSTMarchFiresOnceAt0300` |
| Winterzeit Oktober, Termin 02:30 | `plan`: `TestDSTOctoberFiresOnce` |
| Container-Stopp mitten im Lauf | `cmd/jidoka`: `TestStopMidRunIsSilent` (abgebrochen, keine Meldung); `plan`: `TestCatchupAfterAbortedRun` (Nachholen) |
| Skript startet Kind, das sich löst, und hängt | `drivers/proc`: `TestTimeoutKillsGroup`, `TestDetachedChildKilled` |
| Job liest die Datenbank oder `/proc` des Servers | **Handschritt 1** (läuft auch in der CI) |
| Job nennt ein Geheimnis nicht | `runs`: `TestUnnamedSecretNotPassed`, `TestCleanEnv` |
| Genanntes Geheimnis fehlt | `runs`: `TestMissingSecretDoesNotStart`; `alerts`: `TestRunErrorFollowsLocale` (Meldung nennt den Namen) |
| Wert eines Geheimnisses auf Seite, API, Log | `web`: `TestNoSecretValueOnPages`, `TestSettingsSecrets`, `TestAPINeverSecret`, `TestSecretActionsNeverEchoValue` (Log, Protokoll), `TestLiveOutput` (laufender Lauf); `settings`: `TestExportHoldsNoSecret` |
| `MASTER_KEY` fehlt oder falsch | `cmd/jidoka`: `TestStartWithBadMasterKey` |
| Geheimnis in Ausgabe, roh und Base64 | `runs`: `TestSecretsMasked`, `TestSecretAtTheCapMasked`; `redact`: `TestWriterAnySplit` (über zwei Stücke verteilt) |
| Apprise nicht erreichbar | `alerts`: `TestAppriseDownFallsBackToMail`; `status`: `TestBoardShowsDownChannel` |
| Störung 02:15, Erholung 03:15, Ruhezeit 22–07 | `alerts`: `TestQuietHoursMergeToOneMessage` |
| `retries = 2`, `after = 2`, täglich | `plan`: `TestRetriesKeepSlot` (ein Ergebnis je Termin); `alerts`: `TestAfterCountsSlotsNotAttempts` |
| `job.toml` beim Neuladen kaputt | `jobs`: `TestReloadDiff` (andere Jobs unberührt); `web`: `TestBoardShowsInvalidJobs`; `alerts`: `TestInvalidFollowsLocale` (Meldung) |
| Ungültiger Wert auf der Seite „Einstellungen“ | `web`: `TestSettingsError`; `settings`: `TestSaveRefusesBadValues`, `TestImportRefused` |
| Gespeicherte Einstellungen nehmen ein Profil oder einen Unterkanal weg | `jobs`: `TestRevalidateChecksJobs` (Profil); `web`: `TestSettingsSaveInvalidatesJob` (Unterkanal); `settings`: `TestProfileRefusesUsed`, `TestImportKeepsUsedProfile` (abgelehnt) |
| Neuladen, während ein Push ankommt | `jobs`: `TestReloadNeverHalf` |
| Gitea beim Start nicht erreichbar | `cmd/jidoka`: `TestStartWithoutGitea`; `jobs`: `TestRepoFailureOnFirstStart` (ohne geholten Stand); `alerts`: `TestRepoErrorReportsAndRecovers` (Meldung) |
| Ping mit unbekanntem Token, 100 Pings je Sekunde | `web`: `TestPingThrottled`; `watch`: `TestRateLimit` |
| Andon-Kachel bei 0, 1 und 50 Jobs | `web`: `TestAPIJobsInOneAnswer`; in Andon: `TestJidokaOneJobRequest` |

## Handschritte

1. **Abschottung der Jobs.** Auf einem Rechner mit Docker
   `scripts/image-test.sh`. Es baut das Image und lässt einen Job als eigenen
   Benutzer nach Datenbank, Datenordner, `/proc` des Servers und anderen
   Jobs greifen. Erwartet: Ende mit 0, darin `db=denied`, `serverenv=denied`,
   `otherenv=denied`.
