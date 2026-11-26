DROP INDEX IF EXISTS reverse_request_statut_idx;

ALTER TABLE reverse_request
    DROP COLUMN processus,
    DROP COLUMN numero_piece,
    DROP COLUMN nom,
    DROP COLUMN prenom,
    DROP COLUMN type_abonne;

DELETE FROM utilisateur WHERE operateur_id IS NULL;
ALTER TABLE utilisateur ALTER COLUMN operateur_id SET NOT NULL;
