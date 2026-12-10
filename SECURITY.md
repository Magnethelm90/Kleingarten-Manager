# Sicherheit

## Unterstützte Versionen

Sicherheitskorrekturen gibt es nur für die jeweils neueste Version. Bitte vor einer Meldung auf die aktuelle
Version aktualisieren (im Programm: Einstellungen → »Nach Updates suchen«).

| Version            | Sicherheitskorrekturen |
| ------------------ | ---------------------- |
| neueste 1.x        | ja                     |
| ältere Versionen   | nein                   |

## Wie das Programm geschützt ist

- Die Oberfläche läuft nur auf dem eigenen Rechner (`127.0.0.1`) und ist aus dem Netz nicht erreichbar.
- Anfragen mit fremdem `Host` oder fremder Herkunft (`Origin`) werden abgewiesen (Schutz gegen DNS-Rebinding
  und CSRF); ändernde Anfragen brauchen zusätzlich einen eigenen Kopf, den fremde Webseiten nicht senden können.
- Strenge Content-Security-Policy, keine Inhalte von fremden Servern; nur die Update-Prüfung fragt GitHub.
- Passwörter werden mit PBKDF2-SHA256 (600 000 Durchläufe) gespeichert; nach fünf Fehlversuchen wird der Zugang
  gesperrt, getrennt für Admin und Kassenprüfer.
- Alle Daten bleiben lokal im Datenordner. Hinweise zum Datenschutz stehen in [`DATENSCHUTZ.md`](DATENSCHUTZ.md).

## Eine Sicherheitslücke melden

Bitte **kein öffentliches Issue** mit Einzelheiten anlegen. Stattdessen:

1. Auf GitHub im Projekt [Kleingarten-Manager](https://github.com/Magnethelm90/Kleingarten-Manager) unter
   **Security → Report a vulnerability** eine vertrauliche Meldung schreiben.
2. Beschreiben, was passiert, mit welcher Version und welchem Betriebssystem, und wenn möglich die Schritte,
   mit denen es sich nachstellen lässt. Bitte keine echten Pächterdaten mitschicken.

Du bekommst in der Regel innerhalb von 14 Tagen eine Antwort. Bestätigt sich die Lücke, erscheint eine
korrigierte Version; in den Versionshinweisen wird die Meldung auf Wunsch mit Namen erwähnt. Wird sie nicht als
Lücke eingestuft, erklären wir, warum.
