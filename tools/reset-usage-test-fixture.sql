\set ON_ERROR_STOP on
INSERT INTO users(email,password_hash,balance) VALUES ('reset-usage-fixture@example.test','local-test-only',12.345) RETURNING id AS fixture_user \gset
INSERT INTO accounts(name,platform,type) VALUES ('reset-usage-fixture','openai','apikey') RETURNING id AS fixture_account \gset
INSERT INTO api_keys(user_id,key,name) VALUES (:fixture_user,'local-reset-usage-test-key','reset-usage-fixture') RETURNING id AS fixture_key \gset
INSERT INTO usage_logs(user_id,api_key_id,account_id,model,input_tokens,output_tokens,total_cost,actual_cost)
VALUES (:fixture_user,:fixture_key,:fixture_account,'local-test-model',100,50,0.2,0.1) RETURNING id AS fixture_usage \gset
INSERT INTO billing_usage_entries(usage_log_id,user_id,api_key_id,billing_type,delta_usd)
VALUES (:fixture_usage,:fixture_user,:fixture_key,0,0.1);
INSERT INTO usage_dashboard_hourly(bucket_start,total_requests,actual_cost) VALUES (date_trunc('hour',now()),1,0.1);
INSERT INTO usage_dashboard_daily(bucket_date,total_requests,actual_cost) VALUES (current_date,1,0.1);
INSERT INTO usage_billing_dedup(request_id,api_key_id,request_fingerprint)
VALUES ('local-reset-test',:fixture_key,'local-fingerprint');
\i /tmp/reset-usage-preserve-balances.sql
DO $$
BEGIN
  IF (SELECT balance FROM users WHERE email='reset-usage-fixture@example.test') <> 12.345 THEN
    RAISE EXCEPTION 'Balance changed';
  END IF;
  IF (SELECT count(*) FROM usage_logs) <> 0
    OR (SELECT count(*) FROM billing_usage_entries) <> 0
    OR (SELECT count(*) FROM usage_dashboard_hourly) <> 0
    OR (SELECT count(*) FROM usage_dashboard_daily) <> 0 THEN
    RAISE EXCEPTION 'Usage not cleared';
  END IF;
  IF (SELECT count(*) FROM usage_billing_dedup WHERE request_id='local-reset-test') <> 1 THEN
    RAISE EXCEPTION 'Dedup was deleted';
  END IF;
END $$;
\echo 'Seeded-data verification passed: usage cleared; balance, key, dedup retained.'
