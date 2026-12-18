-- Cuentas independientes por método de autenticación.
-- users.id es el identificador único de cuenta; users.email deja de ser único global.
-- La autenticación se resuelve exclusivamente por user_identities(provider, provider_subject).
--
-- La comprobación previa aborta de forma segura si existen identidades del modelo
-- anterior (cualquier origen distinto de google_signup), varias identidades por usuario
-- o correos normalizados ambiguos entre cuentas OTP históricas.

DO $$
DECLARE
    bad_rows TEXT;
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conrelid = 'users'::regclass
          AND conname = 'users_email_key'
          AND contype = 'u'
    ) THEN
        RAISE EXCEPTION 'Migración 004 abortada: no se encontró la restricción única users_email_key sobre users.email';
    END IF;

    SELECT string_agg(i.id::text || ' (provider=' || i.provider || ', link_origin=' || i.link_origin || ')', ', ')
    INTO bad_rows
    FROM user_identities i
    WHERE i.provider <> 'google'
       OR i.link_origin <> 'google_signup';
    IF bad_rows IS NOT NULL THEN
        RAISE EXCEPTION 'Migración 004 abortada: hay identidades que requieren revisión manual antes de aplicar cuentas independientes: %', bad_rows;
    END IF;

    SELECT string_agg(d.user_id::text, ', ')
    INTO bad_rows
    FROM (
        SELECT user_id
        FROM user_identities
        GROUP BY user_id
        HAVING count(*) > 1
    ) d;
    IF bad_rows IS NOT NULL THEN
        RAISE EXCEPTION 'Migración 004 abortada: usuarios con más de una identidad de autenticación requieren revisión manual: %', bad_rows;
    END IF;

    SELECT string_agg(d.user_id::text || ' (' || d.email || ')', ', ')
    INTO bad_rows
    FROM (
        SELECT min(u.id::text) AS user_id, lower(btrim(u.email)) AS email
        FROM users u
        WHERE NOT EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = u.id)
        GROUP BY lower(btrim(u.email))
        HAVING count(*) > 1
    ) d;
    IF bad_rows IS NOT NULL THEN
        RAISE EXCEPTION 'Migración 004 abortada: usuarios OTP históricos comparten correo normalizado y no pueden recibir identidad email_otp sin ambigüedad: %', bad_rows;
    END IF;

    SELECT string_agg(u.id::text || ' (' || lower(btrim(u.email)) || ')', ', ')
    INTO bad_rows
    FROM users u
    WHERE NOT EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = u.id)
      AND EXISTS (
          SELECT 1
          FROM user_identities i
          WHERE i.provider = 'email_otp'
            AND i.provider_subject = lower(btrim(u.email))
      );
    IF bad_rows IS NOT NULL THEN
        RAISE EXCEPTION 'Migración 004 abortada: el correo de estas cuentas sin identidad ya está asociado a otra identidad email_otp: %', bad_rows;
    END IF;

    SELECT string_agg(u.id::text || ' (' || u.email || ')', ', ')
    INTO bad_rows
    FROM users u
    WHERE lower(btrim(u.email)) <> u.email;
    IF bad_rows IS NOT NULL THEN
        RAISE EXCEPTION 'Migración 004 abortada: hay correos históricos no normalizados que requieren revisión manual: %', bad_rows;
    END IF;
END $$;

-- La vinculación antigua (legacy_auto_link/needs_review) y explicit pertenecen al
-- modelo de cuenta compartida y no se conservan como orígenes válidos del nuevo modelo.
ALTER TABLE user_identities
    DROP CONSTRAINT user_identities_link_origin_check;

ALTER TABLE users
    DROP CONSTRAINT users_email_key;

CREATE INDEX idx_users_email ON users (email);

-- Cada cuenta histórica que aún no tiene identidad se considera una cuenta OTP.
-- Las cuentas con identidad Google google_signup conservan únicamente esa identidad.
INSERT INTO user_identities (user_id, provider, provider_subject, email_at_link, link_origin)
SELECT u.id, 'email_otp', lower(btrim(u.email)), lower(btrim(u.email)), 'otp_signup'
FROM users u
WHERE NOT EXISTS (
    SELECT 1 FROM user_identities i WHERE i.user_id = u.id
);

ALTER TABLE user_identities
    DROP CONSTRAINT user_identities_provider_user_key;

ALTER TABLE user_identities
    ADD CONSTRAINT user_identities_user_id_key UNIQUE (user_id),
    ADD CONSTRAINT user_identities_provider_check CHECK (provider IN ('email_otp', 'google')),
    ADD CONSTRAINT user_identities_link_origin_check
        CHECK (link_origin IN ('otp_signup', 'google_signup', 'legacy_auto_link', 'needs_review'));

COMMENT ON TABLE users IS
    'Cuentas GATEWAY. users.id es el identificador único; users.email no es único global y puede repetirse entre métodos de autenticación.';
COMMENT ON COLUMN users.email IS
    'Correo normalizado. No identifica una cuenta por sí solo: la autenticación se resuelve por user_identities(provider, provider_subject).';
COMMENT ON TABLE user_identities IS
    'Identidad de acceso única por cuenta (UNIQUE user_id). La resolución de usuario es exclusivamente por (provider, provider_subject).';
COMMENT ON COLUMN user_identities.provider IS
    'Proveedor de autenticación: email_otp o google.';
COMMENT ON COLUMN user_identities.provider_subject IS
    'Subject estable del proveedor: correo normalizado para email_otp; sub verificado de Google para google.';
COMMENT ON COLUMN user_identities.email_at_link IS
    'Correo normalizado asociado a la identidad en el momento de crearla; no es una restricción única.';
COMMENT ON COLUMN user_identities.link_origin IS
    'Origen de la identidad: otp_signup, google_signup, legacy_auto_link o needs_review.';
