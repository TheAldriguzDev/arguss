import { useSearchParams } from "react-router-dom";
import { useData } from "../../hooks/useData";
import { RefreshCw } from "lucide-react";
import { useState } from "react";
import { Button } from "../../components/ui/button";
import { api } from "../../services/api";
import type { ListQuery } from "../../types/api";
import {
  ErrorState,
  Filters,
  Loading,
  PageHeading,
  Pagination,
  RedemptionTable,
} from "../../components/shared";
export function History() {
  const [params, setParams] = useSearchParams();
  const updateFilter = (key: string, value: string) => {
    const next = new URLSearchParams(params);
    if (value) next.set(key, value);
    else next.delete(key);
    setParams(next);
  };
  const [search, ss] = useState(""),
    [risk, sr] = [
      params.get("riskLevel") || "",
      (value: string) => updateFilter("riskLevel", value),
    ] as const,
    [decision, sd] = [
      params.get("decision") || "",
      (value: string) => updateFilter("decision", value),
    ] as const,
    [page, sp] = useState(1);
  const { data, error, reload } = useData(
    () =>
      api.redemptions({
        search,
        riskLevel: risk as ListQuery["riskLevel"],
        decision: decision as ListQuery["decision"],
        page,
        pageSize: 8,
      }),
    [search, risk, decision, page],
  );
  return (
    <>
      <PageHeading
        eyebrow="PROMOTION INTELLIGENCE"
        title="Redemptions"
        description="Every coupon. Every decision. One clear view."
      />
      <section className="card">
        <div className="card-heading">
          <div>
            <h2>Redemption history</h2>
            <p>Monitor approved, rejected, and pending redemptions.</p>
          </div>
          <Button variant="outline" onClick={reload}>
            <RefreshCw size={14} />
            Refresh
          </Button>
        </div>
        <Filters
          search={search}
          setSearch={(s) => {
            ss(s);
            sp(1);
          }}
          risk={risk}
          setRisk={(s) => {
            sr(s);
            sp(1);
          }}
        >
          <select
            aria-label="Filter by decision"
            value={decision}
            onChange={(e) => {
              sd(e.target.value);
              sp(1);
            }}
          >
            <option value="">All decisions</option>
            <option value="approved">Approved</option>
            <option value="rejected">Rejected</option>
            <option value="review">In review</option>
          </select>
        </Filters>
        {error ? (
          <ErrorState message={error} retry={reload} />
        ) : data ? (
          <>
            <RedemptionTable rows={data.data} />
            <Pagination pagination={data.pagination} onChange={sp} />
          </>
        ) : (
          <Loading />
        )}
      </section>
    </>
  );
}
