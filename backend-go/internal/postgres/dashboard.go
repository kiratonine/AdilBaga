package postgres

import (
	"adilbaga/backend-go/internal/dashboard"
	"context"
	"encoding/json"
)

var _ dashboard.Repository = (*Repository)(nil)

// One roundtrip, final aggregates only. No Product DTO hydration or N+1.
// A store is visible only when the current snapshot has an offer for it: the API role cannot read source_runs,
// and a store row without data (before the first publish, after a rollback) must not show an empty basket.
// The basket is seasonal (New Year): three chains, FIX_PRICE has none; a slot's price is for its whole quantity.
// Units: kg = weighed goods only, per kilogram; egg = per egg from a pack of 1 or 10; pack = per piece or pack.
const dashboardSQL = `WITH current_snapshot AS (
 SELECT id FROM public.snapshots WHERE status='published' AND "publishedAt" IS NOT NULL ORDER BY "publishedAt" DESC,id DESC LIMIT 1
), visible_stores AS (
 SELECT s.id,s.code,s.name FROM public.stores s WHERE EXISTS (
 SELECT 1 FROM public.offers o WHERE o."snapshotId"=(SELECT id FROM current_snapshot) AND o."storeId"=s.id)
), usable AS MATERIALIZED (
 SELECT p.id,p.name,p."categoryId",p.attributes,o.id offer_id,o."storeId",o.price,o."snapshotAt"
 FROM public.canonical_products p JOIN public.offers o ON o."canonicalProductId"=p.id
 WHERE o."snapshotId"=(SELECT id FROM current_snapshot) AND o."inStock" AND o.price>0
), aggregates AS (
 SELECT id,name,min(price) min_price,max(price) max_price,
 count(DISTINCT "storeId") chains,max("snapshotAt") snapshot_at
 FROM usable GROUP BY id,name
), spreads AS (
 SELECT id,name,min_price,max_price,
 floor(((max_price-min_price)::float8/min_price)*10000+0.5)/100 difference
 FROM aggregates WHERE chains>=2
), slots(ord,slug,name,category,qty,unit,include,exclude,weight_lo,weight_hi,fat_lo) AS (
 VALUES (1,'basket-chicken','Курица тушкой, 2 кг','meat',2::numeric,'kg','^(куры|курица|тушка|мясо кур: тушка|мяс/пр тушка)','гриль|бульон|[0-9] ?кг|табака|филе|суп|рагу|копч|запеч|марин|утк|утин|индей|перепел|кролик|гус|крыл|бедр|голен|окороч|окорок|грудк|грудин|печень|печен|желуд|сердеч|фарш|набор|четверт|половин|спинк|лапк|каркас',NULL::numeric,NULL::numeric,NULL::numeric),
 (2,'basket-potato','Картофель, 2 кг','vegetables',2,'kg','^картофель','пюре|батат|мини',NULL,NULL,NULL),
 (3,'basket-beet','Свёкла, 1 кг','vegetables',1,'kg','^св[её]кла','нарез|вар[её]н|корей|марин|квашен',NULL,NULL,NULL),
 (4,'basket-eggs','Яйца, 20 шт','eggs',20,'egg','^яйц','перепел',NULL,NULL,NULL),
 (5,'basket-cucumber','Огурцы, 1 кг','vegetables',1,'kg','^(овощи )?огур(ец|цы)','сол[её]н|марин|малосол|квашен|бочков|корей',NULL,NULL,NULL),
 (6,'basket-tomato','Помидоры, 1 кг','vegetables',1,'kg','^(овощи )?помидор','черри|вялен|марин|сол[её]н|малосол|квашен|бочков|корей',NULL,NULL,NULL),
 (7,'basket-mandarin','Мандарины, 2 кг','vegetables',2,'kg','^мандарин','вялен|сушен',NULL,NULL,NULL),
 (8,'basket-apple','Яблоки, 1 кг','vegetables',1,'kg','^яблок','вялен|сушен|мочен',NULL,NULL,NULL),
 (9,'basket-lemon','Лимон, 0,5 кг','vegetables',0.5,'kg','^лимоны?($| )','вялен|сушен',NULL,NULL,NULL),
 (10,'basket-smetana','Сметана 200 г, 2 шт','dairy',2,'pack','^сметана','продукт',180,200,NULL),
 (11,'basket-butter','Сливочное масло 180 г','dairy',1,'pack','масло','спред|растит',180,180,72.5),
 (12,'basket-baguette','Багет, 2 шт','bread',2,'pack','багет','чеснок|чесночн|сыр|мини|сендвич|начин|[0-9] ?шт|луков|ветчин',NULL,NULL,NULL)
), lines AS (
 SELECT u."storeId",slots.ord,u.id,u.name,
 round(CASE slots.unit
 WHEN 'kg' THEN CASE WHEN b."soldByWeight" THEN u.price*1000*slots.qty/b."basisGrams" END
 WHEN 'egg' THEN u.price*slots.qty/CASE
 WHEN u.attributes->'packageCount' IS NULL THEN CASE WHEN u.name ~* '/10([^0-9]|$)|десяток' THEN 10 END
 WHEN jsonb_typeof(u.attributes->'packageCount')='number'
 THEN CASE WHEN (u.attributes->>'packageCount')::numeric IN (1,10) THEN (u.attributes->>'packageCount')::numeric END
 END
 ELSE CASE WHEN b."soldByWeight" IS NOT TRUE THEN u.price*slots.qty END
 END) price
 FROM usable u JOIN public.categories c ON c.id=u."categoryId"
 JOIN slots ON slots.category=c.slug AND u.name ~* slots.include AND u.name !~* slots.exclude
 AND (slots.weight_lo IS NULL OR CASE WHEN jsonb_typeof(u.attributes->'weightGrams')='number'
 THEN (u.attributes->>'weightGrams')::numeric END BETWEEN slots.weight_lo AND slots.weight_hi)
 AND (slots.fat_lo IS NULL OR CASE WHEN jsonb_typeof(u.attributes->'fatPercent')='number'
 THEN (u.attributes->>'fatPercent')::numeric END >= slots.fat_lo)
 LEFT JOIN public.offer_price_basis b ON b."offerId"=u.offer_id AND b."snapshotId"=(SELECT id FROM current_snapshot)
), candidates AS (
 SELECT "storeId",ord,id,name,price,
 row_number() OVER (PARTITION BY "storeId",ord ORDER BY price,id COLLATE "C") choice
 FROM lines WHERE price IS NOT NULL
), baskets AS (
 SELECT s.code,s.name,sum(coalesce(best.price,0)) total,
 jsonb_agg(jsonb_build_object('categorySlug',slots.slug,'categoryName',slots.name,
 'productId',best.id,'name',best.name,'price',best.price) ORDER BY slots.ord) items
 FROM visible_stores s CROSS JOIN slots
 LEFT JOIN candidates best ON best."storeId"=s.id AND best.ord=slots.ord AND best.choice=1
 WHERE s.code::text<>'FIX_PRICE'
 GROUP BY s.id,s.code,s.name
)
SELECT jsonb_build_object(
 'summary',jsonb_build_object('canonicalProducts',(SELECT count(*) FROM aggregates),
 'stores',(SELECT count(*) FROM visible_stores),
 'matchedAcrossStores',(SELECT count(*) FROM spreads),
 'snapshotAt',coalesce((SELECT to_char(max(snapshot_at),'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"') FROM aggregates),'')),
 'priceSpreads',coalesce((SELECT jsonb_agg(jsonb_build_object('productId',id,'name',name,
 'minPrice',min_price,'maxPrice',max_price,'differencePercent',difference)
 ORDER BY difference DESC,id COLLATE "ru-x-icu") FROM spreads),'[]'::jsonb),
 'locations',coalesce((SELECT jsonb_agg(jsonb_build_object('storeCode',s.code,'storeName',s.name,
 'name',l.name,'address',l.address,'latitude',l.latitude,'longitude',l.longitude)
 ORDER BY s.code,l.name,l.id) FROM public.store_locations l JOIN visible_stores s ON s.id=l."storeId"),'[]'::jsonb),
 'baskets',coalesce((SELECT jsonb_agg(jsonb_build_object('storeCode',code,'storeName',name,'total',total,'items',items)
 ORDER BY CASE code WHEN 'DINA' THEN 1 WHEN 'DANA' THEN 2 WHEN 'ANVAR' THEN 3 END)
 FROM baskets),'[]'::jsonb)) FROM current_snapshot`

func (r *Repository) GetDashboard(ctx context.Context) (dashboard.Dashboard, error) {
	var result dashboard.Dashboard
	var raw []byte
	if err := r.db.QueryRow(ctx, dashboardSQL).Scan(&raw); err != nil {
		return result, databaseError(err)
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return result, databaseError(err)
	}
	return result, nil
}
