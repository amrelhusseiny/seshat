import { Link, useSearchParams } from "react-router-dom";
import AuthPageLayout from "@/components/AuthPageLayout";
import PasswordSignInForm from "@/components/PasswordSignInForm";
import { useInstance } from "@/contexts/InstanceContext";
import { ROUTES } from "@/router/routes";
import { AUTH_REDIRECT_PARAM, getSafeRedirectPath } from "@/utils/auth-redirect";
import { useTranslate } from "@/utils/i18n";

/**
 * A single-user deployment has one account. Sign-in offers the password form
 * and, when password auth is disabled, the admin recovery page; there are no
 * identity providers to choose and no second account to register.
 */
const SignIn = () => {
  const t = useTranslate();
  const { generalSetting: instanceGeneralSetting } = useInstance();
  const [searchParams] = useSearchParams();
  const redirectTarget = getSafeRedirectPath(searchParams.get(AUTH_REDIRECT_PARAM));
  const passwordAuthAllowed = !instanceGeneralSetting.disallowPasswordAuth;

  if (!passwordAuthAllowed) {
    return (
      <AuthPageLayout title={t("auth.signin-unavailable-title")} description={t("auth.signin-unavailable-description")}>
        <Link to={ROUTES.AUTH_ADMIN} className="mu-body text-mu-accent hover:underline" viewTransition>
          {t("auth.admin-sign-in")}
        </Link>
      </AuthPageLayout>
    );
  }

  return (
    <AuthPageLayout title={t("common.sign-in")}>
      <PasswordSignInForm redirectPath={redirectTarget} />
    </AuthPageLayout>
  );
};

export default SignIn;
