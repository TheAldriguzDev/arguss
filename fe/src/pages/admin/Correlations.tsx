import { useData } from "../../hooks/useData";
import {
  ArrowRight,
  Check,
  CheckCircle2,
  Eye,
  Info,
  Network,
} from "lucide-react";
import React, { useContext, useState } from "react";
import { Button } from "../../components/ui/button";
import { api } from "../../services/api";
import type { ListQuery } from "../../types/api";
import {
  Avatar,
  Badge,
  Empty,
  ErrorState,
  Filters,
  Loading,
  PageHeading,
  Pagination,
} from "../../components/shared";
import { Toast } from "../../context";
export function Correlations() {
  const [search, ss] = useState(""),
    [risk, sr] = useState(""),
    [page, sp] = useState(1);
  const { data, error, reload } = useData(
    () =>
      api.correlations({
        search,
        riskLevel: risk as ListQuery["riskLevel"],
        page,
        pageSize: 6,
      }),
    [search, risk, page],
  );
  const toast = useContext(Toast);
  const [busy, sb] = useState("");
  return (
    <>
      <PageHeading
        eyebrow="CONNECTED ACCOUNT INTELLIGENCE"
        title="Account correlations"
        description="Discover the connections. Investigate the evidence. Make informed decisions."
      />
      <div className="notice correlation-notice">
        <Info size={18} />
        <div>
          <strong>A connection is a starting point, not a verdict.</strong>
          <p>
            Shared attributes may be legitimate. Review the evidence before
            taking action.
          </p>
        </div>
      </div>
      <section className="card">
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
        />
      </section>
      {error ? (
        <ErrorState message={error} retry={reload} />
      ) : data ? (
        <>
          <div className="correlation-grid">
            {data.data.map((c) => (
              <section className="card correlation-card" key={c.id}>
                <div className="card-heading">
                  <Badge value={c.riskLevel} />
                  <span className="muted">{c.confidence}% confidence</span>
                </div>
                <div className="account-network">
                  {c.accounts.map((u, i) => (
                    <React.Fragment key={u.id}>
                      {i > 0 && (
                        <div className="network-line">
                          <Network size={19} />
                        </div>
                      )}
                      <div>
                        <Avatar name={u.name} />
                        <strong>{u.name}</strong>
                        <small>{u.email}</small>
                      </div>
                    </React.Fragment>
                  ))}
                </div>
                <div className="evidence">
                  <span className="eyebrow">LINKED ACCOUNT EVIDENCE</span>
                  {c.evidence.map((e) => (
                    <div key={e.type}>
                      <CheckCircle2 size={14} />
                      {e.description}
                    </div>
                  ))}
                </div>
                <div className="correlation-footer">
                  <span
                    className={`badge ${c.status === "open" ? "review" : "low"}`}
                  >
                    {c.status === "open" ? (
                      <Eye size={13} />
                    ) : (
                      <Check size={13} />
                    )}{" "}
                    {c.status === "open" ? "Needs investigation" : "Dismissed"}
                  </span>
                  <Button
                    variant="ghost"
                    size="sm"
                    disabled={busy === c.id}
                    onClick={async () => {
                      sb(c.id);
                      try {
                        await api.updateCorrelation(
                          c.id,
                          c.status === "open" ? "dismissed" : "open",
                        );
                        toast(
                          c.status === "open"
                            ? "Correlation dismissed"
                            : "Investigation reopened",
                        );
                        reload();
                      } catch (e) {
                        toast((e as Error).message);
                      } finally {
                        sb("");
                      }
                    }}
                  >
                    {c.status === "open" ? "Dismiss link" : "Reopen"}
                    <ArrowRight size={13} />
                  </Button>
                </div>
              </section>
            ))}
          </div>
          {!data.data.length && <Empty />}
          <Pagination pagination={data.pagination} onChange={sp} />
        </>
      ) : (
        <Loading />
      )}
    </>
  );
}
