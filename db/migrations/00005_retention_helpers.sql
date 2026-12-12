-- +goose Up
-- Drops monthly partitions (named <parent>_yYYYYmMM by hookline_ensure_partitions) whose
-- whole range ends on or before cutoff. Returns the dropped partition names.
-- +goose StatementBegin
CREATE FUNCTION hookline_drop_partitions_before(parent regclass, cutoff timestamptz)
RETURNS SETOF text LANGUAGE plpgsql AS $$
DECLARE
  r record;
  month_start date;
BEGIN
  FOR r IN
    SELECT c.relname
    FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
    WHERE i.inhparent = parent
  LOOP
    IF r.relname ~ '_y[0-9]{4}m[0-9]{2}$' THEN
      month_start := to_date(substring(r.relname from '_y([0-9]{4})m') || '-' ||
                             substring(r.relname from 'm([0-9]{2})$') || '-01', 'YYYY-MM-DD');
      IF (month_start + interval '1 month') <= cutoff THEN
        EXECUTE format('DROP TABLE %I', r.relname);
        RETURN NEXT r.relname;
      END IF;
    END IF;
  END LOOP;
END;
$$;
-- +goose StatementEnd

-- +goose Down
SELECT 1;
