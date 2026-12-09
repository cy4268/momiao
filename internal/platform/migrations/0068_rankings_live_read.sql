DROP TABLE IF EXISTS
 rankings.publication_events,
 rankings.rebuild_jobs,
 rankings.published_pointers,
 rankings.entries,
 rankings.snapshots
CASCADE;

DROP FUNCTION IF EXISTS
 rankings.build_game_entries(uuid),
 rankings.build_rp_entries(uuid, uuid),
 rankings.guard_snapshot_finalization();

CREATE FUNCTION rankings.read_game_entries(p_start timestamptz, p_end timestamptz)
RETURNS TABLE(metric text, newapi_user_id bigint, display_name text, avatar_id text,
 value numeric, has_gambler_badge boolean)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog SET TimeZone='UTC' AS $$
WITH facts AS (
 SELECT r.newapi_user_id,r.record_type,r.stake_units,r.net_change_units,
  CASE WHEN r.record_type='POKER_HAND' THEN parent.ended_at ELSE r.ended_at END occurred_at
 FROM games.history_source_rows r
 LEFT JOIN games.history_source_rows parent ON r.record_type='POKER_HAND'
  AND parent.record_type='POKER_SESSION' AND parent.source_id=r.parent_source_id
  AND parent.newapi_user_id=r.newapi_user_id AND parent.display_status='SETTLED'
 WHERE r.display_status='SETTLED'
  AND (r.record_type<>'POKER_HAND' OR parent.source_id IS NOT NULL)
), totals AS (
 SELECT newapi_user_id,
 coalesce(sum(net_change_units) FILTER(WHERE record_type IN('DIRECT_PLAY_ROUND','POKER_SESSION')),0) profit,
 coalesce(max(greatest(net_change_units,0)) FILTER(WHERE record_type IN('DIRECT_PLAY_ROUND','POKER_HAND')),0) biggest,
 coalesce(sum(stake_units) FILTER(WHERE record_type IN('DIRECT_PLAY_ROUND','POKER_HAND')),0) wagered,
 coalesce(sum(net_change_units) FILTER(WHERE record_type='POKER_SESSION'),0) poker_profit
 FROM facts WHERE occurred_at>=p_start AND (p_end IS NULL OR occurred_at<p_end) GROUP BY newapi_user_id
)
SELECT m.metric,t.newapi_user_id,p.display_name,p.avatar_id,m.value,
 EXISTS(SELECT 1 FROM identity.account_badges b WHERE b.newapi_user_id=t.newapi_user_id AND b.badge_code='gambler-ruler-202609')
FROM totals t JOIN identity.master_profiles p USING(newapi_user_id)
CROSS JOIN LATERAL (VALUES ('GAME_PROFIT',t.profit),('BIGGEST_WIN',t.biggest),
 ('TOTAL_WAGERED',t.wagered),('POKER_PROFIT',t.poker_profit)) m(metric,value)
WHERE m.value<>0
$$;

CREATE FUNCTION rankings.read_rp_entries(p_start timestamptz, p_end timestamptz)
RETURNS TABLE(metric text, model_scope text, model_id text, newapi_user_id bigint, display_name text, avatar_id text,
 value numeric, calls numeric, errors numeric, credits_units numeric, models jsonb, has_gambler_badge boolean)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog SET TimeZone='UTC' AS $$
WITH requests AS (
 SELECT DISTINCT ON (newapi_user_id,logical_request_id) * FROM economy.request_attributions
 ORDER BY newapi_user_id,logical_request_id,imported_at DESC,source_instance_id DESC
), by_model AS (
 SELECT newapi_user_id,request_model_id_snapshot model_id,
 coalesce(nullif((array_agg(request_model_name_snapshot ORDER BY completed_at DESC,source_event_id DESC))[1],''),'未指定模型') model_name,
 count(*) FILTER(WHERE final_status='SUCCESS')::numeric calls,
 count(*) FILTER(WHERE final_status IN('ERROR','CANCELLED_POST_UPSTREAM'))::numeric errors,
 sum(charged_raw_quota)::numeric credits
 FROM requests
 WHERE key_purpose_snapshot='ROLEPLAY' AND entered_model_flow
  AND final_status IN('SUCCESS','ERROR','CANCELLED_POST_UPSTREAM')
  AND requested_at>=p_start AND (p_end IS NULL OR requested_at<p_end)
 GROUP BY newapi_user_id,request_model_id_snapshot
), grouped AS (
 SELECT newapi_user_id,'MODEL'::text model_scope,model_id,calls,errors,credits,
 jsonb_build_array(jsonb_build_object('model_id',model_id,'display_name',model_name,
 'calls',calls::text,'errors',errors::text,'credits_units',credits::text)) models FROM by_model
 UNION ALL
 SELECT newapi_user_id,'ALL','',sum(calls),sum(errors),sum(credits),
 jsonb_agg(jsonb_build_object('model_id',model_id,'display_name',model_name,
 'calls',calls::text,'errors',errors::text,'credits_units',credits::text) ORDER BY model_id COLLATE "C")
 FROM by_model GROUP BY newapi_user_id
)
SELECT m.metric,t.model_scope,t.model_id,t.newapi_user_id,p.display_name,p.avatar_id,m.value,t.calls,t.errors,t.credits,t.models,
 EXISTS(SELECT 1 FROM identity.account_badges b WHERE b.newapi_user_id=t.newapi_user_id AND b.badge_code='gambler-ruler-202609')
FROM grouped t JOIN identity.master_profiles p USING(newapi_user_id)
CROSS JOIN LATERAL (VALUES ('RP_CALLS',t.calls),('RP_ERRORS',t.errors),('RP_CREDITS',t.credits)) m(metric,value)
WHERE m.value<>0
$$;

-- The other runtime queues remain observable after the rankings queue is removed.
CREATE OR REPLACE FUNCTION ops.runtime_job_items()
RETURNS TABLE(kind text,job_id text,target_id text,state text,pending boolean,attention boolean,run_at timestamptz,updated_at timestamptz,legacy boolean)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog AS $$
 SELECT 'ANNOUNCEMENTS'::text,job_key,announcement_id::text,status,true,false,due_at,created_at,false
 FROM content.announcement_jobs WHERE status='PENDING'
 UNION ALL
 SELECT 'GAME_ROUNDS',job_id::text,round_id::text,status,status='PENDING',status='NEEDS_REVIEW',run_at,updated_at,false
 FROM games.round_jobs WHERE status IN('PENDING','NEEDS_REVIEW')
 UNION ALL
 SELECT 'REGISTRATION_GRANTS',claim_id::text,claim_id::text,status,true,status='RECOVERING',next_attempt_at,updated_at,false
 FROM platform_meta.registration_grant_jobs WHERE status<>'DONE'
 UNION ALL
 SELECT 'KEY_PURPOSE_SYNC',operation_id::text,token_id::text,status,status='PENDING',status='REJECTED',next_attempt_at,updated_at,true
 FROM platform_meta.api_key_purpose_outbox WHERE status IN('PENDING','REJECTED')
 UNION ALL
 SELECT 'QUOTA_TRANSFERS',transfer_id::text,transfer_id::text,status,status='PENDING',status='NEEDS_REVIEW',created_at,updated_at,true
 FROM economy.quota_transfers WHERE status IN('PENDING','NEEDS_REVIEW')
 UNION ALL
 SELECT 'MAINTENANCE',job_key,maintenance_id::text,status,status='PENDING',status='FAILED',due_at,updated_at,true
 FROM ops.maintenance_jobs WHERE status IN('PENDING','FAILED')
 UNION ALL
 SELECT 'OPS_REMOTE',operation_id::text,operation_id::text,state,state IN('PENDING','DISPATCHING','RETRY'),state='NEEDS_REVIEW',
  CASE WHEN state='DISPATCHING' THEN lease_expires_at ELSE next_attempt_at END,updated_at,true
 FROM ops.remote_dispatches WHERE state IN('PENDING','DISPATCHING','RETRY','NEEDS_REVIEW')
$$;

CREATE OR REPLACE FUNCTION ops.runtime_jobs_read()
RETURNS TABLE(kind text,pending_count bigint,attention_count bigint,due_count bigint,oldest_due_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path=pg_catalog AS $$
 SELECT kinds.kind,count(j.job_id) FILTER(WHERE j.pending),count(j.job_id) FILTER(WHERE j.attention),
 count(j.job_id) FILTER(WHERE j.pending AND j.run_at<=statement_timestamp()),min(j.run_at) FILTER(WHERE j.pending)
 FROM unnest(ARRAY['ANNOUNCEMENTS','GAME_ROUNDS','REGISTRATION_GRANTS','KEY_PURPOSE_SYNC','QUOTA_TRANSFERS','MAINTENANCE','OPS_REMOTE']) kinds(kind)
 LEFT JOIN ops.runtime_job_items() j ON j.kind=kinds.kind GROUP BY kinds.kind
$$;

REVOKE ALL ON ALL FUNCTIONS IN SCHEMA rankings FROM PUBLIC;
