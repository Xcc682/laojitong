-- 仅处理旧版单围栏演示活动；原始坐标、版本或名称已变化时保留现场配置。
WITH original(id, title, version, old_lat, old_lng, campus, lat, lng) AS (VALUES
 ('A-101','渭庄社区清扫',2,25.51000,119.04713,'紫霄西区',25.507477,119.040790),
 ('A-102','校园花圃养护',2,25.51240,119.04920,'紫霄中区',25.509705,119.052903),
 ('A-103','图书馆书架整理',2,25.44930,119.00430,'紫霄中区',25.512381,119.050475),
 ('A-104','操场清洁',2,25.51090,119.05080,'紫霄东区',25.512526,119.057086),
 ('A-105','食堂志愿服务',2,25.44800,119.00520,'紫霄西区',25.507477,119.040790),
 ('A-106','自行车整理',2,25.51300,119.04690,'紫霄西区',25.507477,119.040790),
 ('A-107','校园文明引导',3,25.51220,119.04780,'紫霄中区',25.509705,119.052903),
 ('A-108','档案室整理',2,25.44790,119.00300,'紫霄中区',25.509705,119.052903),
 ('A-109','教学楼走廊清洁',2,25.44970,119.00260,'紫霄东区',25.512526,119.057086),
 ('A-110','校园秩序维护',2,25.44890,119.00460,'紫霄中区',25.512381,119.050475),
 ('A-DRAFT1','社区书屋整理',1,25.51060,119.04800,'紫霄西区',25.507477,119.040790)
), changed AS (
 UPDATE activities a SET campus=o.campus,geo_lat=o.lat,geo_lng=o.lng,
   version=a.version+1,updated_at=now()
 FROM original o,activity_fences f,terms t
 WHERE a.id=o.id AND t.id=a.term_id AND t.is_demo AND a.title=o.title AND a.version=o.version
 AND a.status IN ('published','draft') AND a.opened_at IS NULL
 AND a.geo_lat=o.old_lat::float8 AND a.geo_lng=o.old_lng::float8
 AND f.activity_id=a.id AND f.id='F-'||a.id||'-01' AND f.lat=a.geo_lat AND f.lng=a.geo_lng
 AND NOT EXISTS (SELECT 1 FROM activity_fences g WHERE g.activity_id=a.id AND g.id<>f.id)
 AND NOT EXISTS (SELECT 1 FROM attendance_events ev WHERE ev.activity_id=a.id)
 RETURNING a.id,a.geo_lat,a.geo_lng
)
UPDATE activity_fences f SET lat=c.geo_lat,lng=c.geo_lng
FROM changed c WHERE f.activity_id=c.id;
