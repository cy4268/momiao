CREATE OR REPLACE FUNCTION rankings.read_rp_entries(p_start timestamptz, p_end timestamptz)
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
 WHERE entered_model_flow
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
