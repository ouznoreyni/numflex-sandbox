-- Le compte du régulateur n'appartient à aucun opérateur : il valide ou
-- rejette les demandes de reverse, il ne porte aucun numéro. Il ne peut pas
-- être une ligne d'operateur, puisque la confirmation d'un REVERSE compte
-- toutes les lignes de cette table.
ALTER TABLE utilisateur ALTER COLUMN operateur_id DROP NOT NULL;

-- L'abonné du numéro, figé au moment de la soumission : la plateforme le rend
-- dans la réponse de POST /reverse-requests (capture du 2026-11-23), et la
-- demande REVERSE créée à la validation en reprend le type et le processus.
ALTER TABLE reverse_request
    ADD COLUMN type_abonne  TEXT,
    ADD COLUMN prenom       TEXT,
    ADD COLUMN nom          TEXT,
    ADD COLUMN numero_piece TEXT,
    ADD COLUMN processus    TEXT;

CREATE INDEX reverse_request_statut_idx ON reverse_request (statut, date_demande);
