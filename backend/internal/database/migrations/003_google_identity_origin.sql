-- Procedencia de las identidades externas y clasificación conservadora de filas heredadas.
-- 1) Los usuarios nuevos de Google y su identidad se insertan en la misma transacción
--    y comparten NOW() (timestamp de inicio de la transacción): google_signup.
-- 2) Una identidad creada después del usuario local corresponde al antiguo vínculo
--    automático por coincidencia de email: legacy_auto_link.
-- 3) Cualquier otro caso es ambiguo y queda como needs_review.
ALTER TABLE user_identities
    ADD COLUMN link_origin VARCHAR(32);

UPDATE user_identities i
SET link_origin = CASE
    WHEN i.provider = 'google' AND i.created_at = u.created_at THEN 'google_signup'
    WHEN i.provider = 'google' AND i.created_at > u.created_at THEN 'legacy_auto_link'
    ELSE 'needs_review'
END
FROM users u
WHERE u.id = i.user_id;

UPDATE user_identities
SET link_origin = 'needs_review'
WHERE link_origin IS NULL;

ALTER TABLE user_identities
    ALTER COLUMN link_origin SET NOT NULL,
    ADD CONSTRAINT user_identities_link_origin_check
        CHECK (link_origin IN ('google_signup', 'explicit', 'legacy_auto_link', 'needs_review'));

COMMENT ON COLUMN user_identities.link_origin IS
    'Origen de la identidad: google_signup, explicit (reservado), legacy_auto_link o needs_review';
