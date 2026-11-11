import { useSearchParams } from "react-router-dom";
import { useData } from "../../hooks/useData";
import { Dialog } from "../../components/ui/dialog";
import { ArrowUpRight, Info, Users, X } from "lucide-react";
import { useContext, useState } from "react";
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
export function Directory() {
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
    [status, st] = [
      params.get("status") || "",
      (value: string) => updateFilter("status", value),
    ] as const,
    [page, sp] = useState(1),
    [selected, select] = useState<string | null>(null);
  const { data, error, reload } = useData(
    () =>
      api.users({
        search,
        riskLevel: risk as ListQuery["riskLevel"],
        status: status as ListQuery["status"],
        page,
        pageSize: 8,
      }),
    [search, risk, status, page],
  );
  return (
    <>
      <PageHeading
        eyebrow="ACCOUNT INTELLIGENCE"
        title="Users"
        description="Understand your users and spot accounts that need attention."
      />
      <section className="card">
        <div className="card-heading">
          <div>
            <h2>
              All accounts{" "}
              <span className="count-label">
                {data?.pagination.total ?? "—"}
              </span>
            </h2>
            <p>Search and investigate your platform’s accounts.</p>
          </div>
          <Users size={20} className="muted" />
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
            aria-label="Filter by account status"
            value={status}
            onChange={(e) => {
              st(e.target.value);
              sp(1);
            }}
          >
            <option value="">All statuses</option>
            <option value="active">Active</option>
            <option value="suspended">Suspended</option>
          </select>
        </Filters>
        {error ? (
          <ErrorState message={error} retry={reload} />
        ) : data ? (
          <>
            <div className="table-wrap">
              <table>
                <thead>
                  <tr>
                    <th>ACCOUNT</th>
                    <th>STATUS</th>
                    <th>RISK LEVEL</th>
                    <th>REDEMPTIONS</th>
                    <th>JOINED</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {data.data.map((u) => (
                    <tr key={u.id}>
                      <td>
                        <div className="account-cell">
                          <Avatar name={u.name} />
                          <div>
                            <strong>{u.name}</strong>
                            <small>{u.email}</small>
                          </div>
                        </div>
                      </td>
                      <td>
                        <Badge value={u.status} />
                      </td>
                      <td>
                        <Badge value={u.riskLevel!} />
                      </td>
                      <td>{u.redemptions}</td>
                      <td className="muted">
                        {new Date(u.createdAt).toLocaleDateString("en-US", {
                          month: "short",
                          day: "numeric",
                          year: "numeric",
                        })}
                      </td>
                      <td>
                        <button
                          className="text-link"
                          onClick={() => select(u.id)}
                        >
                          Details
                          <ArrowUpRight size={13} />
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {!data.data.length && <Empty />}
            </div>
            <Pagination pagination={data.pagination} onChange={sp} />
          </>
        ) : (
          <Loading />
        )}
      </section>
      {selected && (
        <UserDetails
          id={selected}
          close={() => select(null)}
          changed={reload}
        />
      )}
    </>
  );
}
export function UserDetails({
  id,
  close,
  changed,
}: {
  id: string;
  close: () => void;
  changed: () => void;
}) {
  const { data, error, reload } = useData(
    () => Promise.all([api.user(id), api.risk(id)]),
    [id],
  );
  const toast = useContext(Toast);
  const [busy, sb] = useState(false);
  return (
    <Dialog onClose={close} label="Account details">
      <section className="modal card" onClick={(e) => e.stopPropagation()}>
        <div className="card-heading">
          <h2>Account details</h2>
          <button aria-label="Close details" onClick={close}>
            <X size={20} />
          </button>
        </div>
        {error ? (
          <ErrorState message={error} retry={reload} />
        ) : data ? (
          <div className="detail-content">
            <Avatar name={data[0].name} />
            <h2>{data[0].name}</h2>
            <p>{data[0].email}</p>
            <div className="detail-badges">
              <Badge value={data[0].status} />
              <Badge value={data[1].riskLevel} />
            </div>
            <dl>
              <dt>Account ID</dt>
              <dd>{data[0].id}</dd>
              <dt>Joined</dt>
              <dd>{new Date(data[0].createdAt).toLocaleDateString()}</dd>
              <dt>Redemptions</dt>
              <dd>{data[0].redemptions}</dd>
            </dl>
            <div className="notice">
              <Info size={17} />
              {data[1].summary}
            </div>
            <Button
              variant="outline"
              disabled={busy}
              onClick={async () => {
                sb(true);
                try {
                  await api.updateUser(
                    id,
                    data[0].status === "active" ? "suspended" : "active",
                  );
                  toast("Account status updated");
                  reload();
                  changed();
                } catch (e) {
                  toast((e as Error).message);
                } finally {
                  sb(false);
                }
              }}
            >
              {data[0].status === "active"
                ? "Suspend account"
                : "Reactivate account"}
            </Button>
          </div>
        ) : (
          <Loading />
        )}
      </section>
    </Dialog>
  );
}
