import { useEffect } from "react";
import { Center, Loader } from "@mantine/core";
import { useQueryClient } from "@tanstack/react-query";
import { Navigate, Route, Routes } from "react-router";
import { qk, useMe } from "./api/hooks";
import { Layout } from "./components/Layout";
import { ChangeLogPage } from "./pages/ChangeLogPage";
import { DhcpPage } from "./pages/DhcpPage";
import { DnsPage } from "./pages/DnsPage";
import { IPMapPage } from "./pages/IPMapPage";
import { LoginPage } from "./pages/LoginPage";
import { SubnetsPage } from "./pages/SubnetsPage";

export function App() {
  const qc = useQueryClient();
  const me = useMe();

  useEffect(() => {
    const onUnauthorized = () => void qc.resetQueries({ queryKey: qk.me });
    window.addEventListener("ipam:unauthorized", onUnauthorized);
    return () => window.removeEventListener("ipam:unauthorized", onUnauthorized);
  }, [qc]);

  if (me.isPending) {
    return (
      <Center h="100vh">
        <Loader />
      </Center>
    );
  }
  if (me.isError || !me.data) return <LoginPage onLogin={() => void qc.invalidateQueries()} />;

  const domain = me.data.dnsDomain;
  return (
    <Layout user={me.data.user}>
      <Routes>
        <Route path="/" element={<Navigate to="/ipmap" replace />} />
        <Route path="/ipmap" element={<IPMapPage domain={domain} />} />
        <Route path="/dhcp" element={<DhcpPage domain={domain} />} />
        <Route path="/dns" element={<DnsPage domain={domain} />} />
        <Route path="/subnets" element={<SubnetsPage />} />
        <Route path="/changelog" element={<ChangeLogPage />} />
        <Route path="*" element={<Navigate to="/ipmap" replace />} />
      </Routes>
    </Layout>
  );
}
