\set ON_ERROR_STOP on
BEGIN;
SET LOCAL lock_timeout = '10s';
SET LOCAL statement_timeout = '5min';
SET LOCAL search_path = public, pg_temp;

DO $$
DECLARE n bigint;
BEGIN
  IF to_regclass('public.usage_logs') IS NULL THEN
    RAISE EXCEPTION 'usage_logs is missing; wrong database?';
  END IF;
  IF to_regclass('public.runway_video_tasks') IS NOT NULL THEN
    EXECUTE 'SELECT count(*) FROM public.runway_video_tasks WHERE settled = false' INTO n;
    IF n > 0 THEN RAISE EXCEPTION '% unsettled Runway tasks; wait before clearing', n; END IF;
  END IF;
  IF to_regclass('public.batch_image_jobs') IS NOT NULL THEN
    EXECUTE 'SELECT count(*) FROM public.batch_image_jobs WHERE settled_at IS NULL' INTO n;
    IF n > 0 THEN RAISE EXCEPTION '% unsettled batch image jobs; inspect before clearing', n; END IF;
  END IF;
END $$;

CREATE TEMP TABLE protected_usage_reset_checks (
  table_name text PRIMARY KEY,
  row_count bigint NOT NULL,
  row_hash text NOT NULL
) ON COMMIT DROP;

DO $$
DECLARE name text; n bigint; digest text;
BEGIN
  FOREACH name IN ARRAY ARRAY[
    'users','api_keys','accounts','groups','settings',
    'user_subscriptions','user_platform_quotas','payment_orders',
    'payment_audit_logs','redeem_codes','user_affiliate_ledger',
    'channel_model_pricing','usage_billing_dedup','usage_billing_dedup_archive',
    'runway_video_tasks','batch_image_jobs','batch_image_items','batch_image_events'
  ] LOOP
    IF to_regclass('public.' || name) IS NOT NULL THEN
      EXECUTE format('LOCK TABLE public.%I IN SHARE MODE', name);
      EXECUTE format(
        'SELECT count(*), md5(COALESCE(string_agg(h, '''' ORDER BY h), '''')) FROM (SELECT md5(to_jsonb(t)::text) h FROM public.%I t) x', name
      ) INTO n, digest;
      INSERT INTO protected_usage_reset_checks VALUES (name, n, digest);
    END IF;
  END LOOP;
END $$;

DO $$
DECLARE name text; targets text := ''; n bigint;
BEGIN
  FOREACH name IN ARRAY ARRAY[
    'usage_logs','billing_usage_entries',
    'usage_dashboard_hourly','usage_dashboard_daily',
    'usage_dashboard_hourly_users','usage_dashboard_daily_users',
    'usage_group_daily_rollups'
  ] LOOP
    IF to_regclass('public.' || name) IS NOT NULL THEN
      EXECUTE format('SELECT count(*) FROM public.%I', name) INTO n;
      RAISE NOTICE 'Clearing %: % rows', name, n;
      targets := targets || CASE WHEN targets = '' THEN '' ELSE ', ' END || format('public.%I', name);
    END IF;
  END LOOP;
  EXECUTE 'TRUNCATE TABLE ' || targets || ' CONTINUE IDENTITY RESTRICT';
END $$;

DO $$
DECLARE saved record; n bigint; digest text;
BEGIN
  FOR saved IN SELECT * FROM protected_usage_reset_checks LOOP
    EXECUTE format(
      'SELECT count(*), md5(COALESCE(string_agg(h, '''' ORDER BY h), '''')) FROM (SELECT md5(to_jsonb(t)::text) h FROM public.%I t) x', saved.table_name
    ) INTO n, digest;
    IF n <> saved.row_count OR digest IS DISTINCT FROM saved.row_hash THEN
      RAISE EXCEPTION 'Protected table changed: %. Rolling back', saved.table_name;
    END IF;
  END LOOP;
END $$;
SELECT count(*) AS remaining_usage_rows FROM public.usage_logs;
COMMIT;
\echo 'Usage cleared. Protected balance, quota, configuration and dedup tables verified unchanged.'
