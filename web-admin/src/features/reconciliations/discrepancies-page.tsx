import { useState } from "react";
import { RefreshCw } from "lucide-react";
import { useTranslation } from "react-i18next";

import { ConfigDrawer } from "@/components/config-drawer";
import { Header } from "@/components/layout/header";
import { Main } from "@/components/layout/main";
import { PageHeader } from "@/components/layout/page-header";
import { ProfileDropdown } from "@/components/profile-dropdown";
import { Search } from "@/components/search";
import { ThemeSwitch } from "@/components/theme-switch";
import { Button } from "@/components/ui/button";
import { DiscrepanciesPanel } from "./discrepancies-panel";

export function DiscrepanciesPage() {
  const { t } = useTranslation();
  const [refreshVersion, setRefreshVersion] = useState(0);

  return (
    <>
      <Header fixed>
        <Search className="me-auto" />
        <ThemeSwitch />
        <ConfigDrawer />
        <ProfileDropdown />
      </Header>

      <Main fixed className="flex min-w-0 flex-1 flex-col gap-4 sm:gap-6">
        <PageHeader
          title={t("discrepancies.title")}
          actions={
            <Button
              variant="outline"
              onClick={() => setRefreshVersion((version) => version + 1)}
            >
              <RefreshCw data-icon="inline-start" />
              {t("common.refresh")}
            </Button>
          }
        />
        <DiscrepanciesPanel refreshVersion={refreshVersion} />
      </Main>
    </>
  );
}
