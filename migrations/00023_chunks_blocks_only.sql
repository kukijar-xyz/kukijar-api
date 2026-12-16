-- +goose Up
-- Chunks saved before blocks (text_md, then attachments) become blocks, as the app used to read them,
-- so the app reads only blocks. Drafts hold a list of chunks; a post's chunk row holds one.
-- +goose StatementBegin
CREATE FUNCTION pg_temp.to_blocks(ch jsonb) RETURNS jsonb LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE WHEN ch ? 'blocks' THEN ch ELSE jsonb_build_object('id', coalesce(ch -> 'id', '""'), 'blocks',
        CASE WHEN coalesce(ch ->> 'text_md', '') ~ '\S' THEN jsonb_build_array(jsonb_build_object('type', 'text', 'md', ch ->> 'text_md')) ELSE '[]'::jsonb END
        || coalesce(ch -> 'attachments', '[]'::jsonb)) END
$$;
-- +goose StatementEnd

UPDATE drafts SET content = jsonb_set(content, '{chunks}',
    (SELECT coalesce(jsonb_agg(pg_temp.to_blocks(ch) ORDER BY i), '[]'::jsonb) FROM jsonb_array_elements(content -> 'chunks') WITH ORDINALITY AS e (ch, i)))
WHERE jsonb_path_exists(content, '$.chunks[*] ? (!exists(@.blocks))');

UPDATE chunks SET content = pg_temp.to_blocks(content) WHERE content IS NOT NULL AND NOT content ? 'blocks';

-- +goose Down
-- Blocks read the same as the old shape did; nothing to undo.
