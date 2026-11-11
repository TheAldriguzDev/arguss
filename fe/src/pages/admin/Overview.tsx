import { RedemptionActivity } from "../../components/RedemptionActivity";
import { useData } from "../../hooks/useData";
import {
  Activity,
  ArrowRight,
  ArrowUpRight,
  Download,
  Network,
  Shield,
  ShieldCheck,
  XCircle,
  RefreshCw,
  Ticket,
  Users,
} from "lucide-react";
import { useContext } from "react";
import { Link } from "react-router-dom";
import { Cell, Pie, PieChart, ResponsiveContainer, Tooltip } from "recharts";
import { Button } from "../../components/ui/button";
import { api } from "../../services/api";
import {
  ErrorState,
  Loading,
  PageHeading,
  RedemptionTable,
  fmt,
} from "../../components/shared";
import { Toast } from "../../context";
export function Overview() {
  const { data: a, error, reload } = useData(() => api.analytics());
  const history = useData(() => api.redemptions({ pageSize: 5 }));
  const toast = useContext(Toast);
  if (error) return <ErrorState message={error} retry={reload} />;
  if (!a) return <Loading />;
  const metrics = [
    {
      label: "Total users",
      to: "/users",
      value: fmt(a.totalUsers),
      icon: Users,
    },
    {
      label: "Active users",
      to: "/users?status=active",
      value: fmt(a.activeUsers),
      icon: Activity,
    },
    {
      label: "Coupon redemptions",
      to: "/redemptions",
      value: fmt(a.couponRedemptions),
      icon: Ticket,
    },
    {
      label: "Suspected abuse",
      to: "/users?riskLevel=high",
      value: fmt(a.suspectedAbuse),
      icon: Shield,
    },
    {
      label: "Rejection rate",
      to: "/redemptions?decision=rejected",
      value: a.rejectionRate + "%",
      icon: XCircle,
    },
  ];
  function exportData() {
    const blob = new Blob([JSON.stringify(a, null, 2)], {
      type: "application/json",
    });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = "argus-analytics.json";
    link.click();
    URL.revokeObjectURL(url);
    toast("Analytics report exported");
  }
  return (
    <>
      <PageHeading
        eyebrow="YOUR WORKSPACE, AT A GLANCE"
        title="Overview"
        description="Review account connections and investigate discount-code abuse."
      >
        <span className="date-range">
          {new Date(a.series[0].date + "T12:00:00Z").toLocaleDateString(
            "en-US",
            { month: "short", day: "numeric" },
          )}{" "}
          –{" "}
          {new Date(
            a.series[a.series.length - 1].date + "T12:00:00Z",
          ).toLocaleDateString("en-US", {
            month: "short",
            day: "numeric",
            year: "numeric",
          })}
        </span>
        <Button
          variant="outline"
          onClick={() => {
            reload();
            history.reload();
          }}
        >
          <RefreshCw size={15} />
          Refresh
        </Button>
        <Button variant="outline" onClick={exportData}>
          <Download size={15} />
          Export report
        </Button>
      </PageHeading>
      <div className="insight-banner">
        <div className="insight-icon">
          <ShieldCheck size={21} />
        </div>
        <div>
          <strong>Account correlation and discount-code abuse</strong>
          <p>
            Investigate shared account attributes and review coupon redemption
            decisions.
          </p>
        </div>
      </div>
      <div className="metrics">
        {metrics.map((m) => (
          <Link
            className="metric card metric-link"
            to={m.to}
            key={m.label}
            aria-label={`View ${m.label.toLowerCase()}`}
          >
            <div className="metric-label">
              {m.label}
              <m.icon size={16} />
            </div>
            <div className="metric-value">{m.value}</div>
            <span className="metric-action">
              View records <ArrowRight size={13} />
            </span>
          </Link>
        ))}
      </div>
      <div className="charts-grid">
        <RedemptionActivity series={a.series} />
        <section className="card distribution">
          <div className="card-heading">
            <div>
              <h2>Decision breakdown</h2>
              <p>All coupon redemptions</p>
            </div>
            <Ticket size={17} className="muted" />
          </div>
          <div className="donut">
            <ResponsiveContainer width="100%" height="100%">
              <PieChart>
                <Pie
                  data={a.decisions}
                  dataKey="value"
                  innerRadius="71%"
                  outerRadius="91%"
                  paddingAngle={3}
                  stroke="none"
                  startAngle={90}
                  endAngle={-270}
                >
                  {["#26996b", "#df7777", "#e3b753"].map((c) => (
                    <Cell fill={c} key={c} />
                  ))}
                </Pie>
                <Tooltip
                  contentStyle={{
                    background: "var(--panel)",
                    borderRadius: 8,
                    border: "1px solid var(--border)",
                  }}
                />
              </PieChart>
            </ResponsiveContainer>
            <div className="donut-center">
              <strong>{fmt(a.couponRedemptions)}</strong>
              <span>Total redemptions</span>
            </div>
          </div>
          <div className="decision-list">
            {a.decisions.map((d, i) => (
              <div key={d.name}>
                <span>
                  <i
                    style={{ background: ["#26996b", "#df7777", "#e3b753"][i] }}
                  />
                  {d.name === "review"
                    ? "In review"
                    : d.name[0].toUpperCase() + d.name.slice(1)}
                </span>
                <strong>{fmt(d.value)}</strong>
                <small>
                  {((d.value / a.couponRedemptions) * 100).toFixed(1)}%
                </small>
              </div>
            ))}
          </div>
        </section>
      </div>
      <section className="card">
        <div className="card-heading">
          <div>
            <h2>
              Recent redemptions <span className="count-label">Latest 5</span>
            </h2>
            <p>Your most recent coupon redemption decisions.</p>
          </div>
          <Link className="text-link" to="/redemptions">
            View all redemptions <ArrowRight size={14} />
          </Link>
        </div>
        {history.data ? (
          <RedemptionTable rows={history.data.data} />
        ) : (
          <Loading />
        )}
      </section>
      <div className="bottom-insight">
        <Network size={20} />
        <div>
          <strong>See the connections behind the accounts.</strong>
          <span>
            {" "}
            Investigate shared attributes and discover potential abuse patterns.
          </span>
        </div>
        <Link to="/correlations">
          Explore correlations <ArrowUpRight size={14} />
        </Link>
      </div>
    </>
  );
}
