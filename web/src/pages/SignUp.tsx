import { create } from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Button } from "@usememos/ui";
import { useState } from "react";
import { Navigate, useSearchParams } from "react-router-dom";
import { setAccessToken } from "@/auth-state";
import AuthNotice from "@/components/AuthNotice";
import AuthPageLayout from "@/components/AuthPageLayout";
import CredentialFields from "@/components/CredentialFields";
import { authServiceClient, userServiceClient } from "@/connect";
import { useAuth } from "@/contexts/AuthContext";
import { useInstance } from "@/contexts/InstanceContext";
import useLoading from "@/hooks/useLoading";
import useNavigateTo from "@/hooks/useNavigateTo";
import { getErrorMessage } from "@/lib/error";
import { ROUTES } from "@/router/routes";
import { User_Role, UserSchema } from "@/types/proto/api/user_service_pb";
import { AUTH_REDIRECT_PARAM, appendSearchParams, getSafeRedirectPath } from "@/utils/auth-redirect";
import { useTranslate } from "@/utils/i18n";

/**
 * The one account is created on first run. After setup this page has no job,
 * so a stale link returns to sign-in instead of opening registration.
 */
const SignUp = () => {
  const t = useTranslate();
  const navigateTo = useNavigateTo();
  const actionBtnLoadingState = useLoading(false);
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [errorMessage, setErrorMessage] = useState("");
  const { initialize: initAuth } = useAuth();
  const { profile, initialize: initInstance } = useInstance();
  const [searchParams] = useSearchParams();
  const redirectTarget = getSafeRedirectPath(searchParams.get(AUTH_REDIRECT_PARAM));
  const signInPath = appendSearchParams(ROUTES.AUTH, searchParams);

  if (!profile.needsSetup) {
    return <Navigate to={signInPath} replace />;
  }

  const handleFormSubmit = async (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault();

    if (username === "" || password === "" || actionBtnLoadingState.isLoading) {
      return;
    }

    try {
      actionBtnLoadingState.setLoading();
      setErrorMessage("");
      const user = create(UserSchema, {
        username,
        password,
        role: User_Role.ADMIN,
      });
      await userServiceClient.createUser({ user });
      const response = await authServiceClient.signIn({
        credentials: {
          case: "passwordCredentials",
          value: { username, password },
        },
      });
      if (response.accessToken) {
        setAccessToken(response.accessToken, response.accessTokenExpireTime ? timestampDate(response.accessTokenExpireTime) : undefined);
      }
      await initAuth();
      await initInstance();
      navigateTo(redirectTarget || ROUTES.HOME, { replace: true });
    } catch (error: unknown) {
      console.error(error);
      setErrorMessage(getErrorMessage(error, t("error.sign-up-failed")));
    }
    actionBtnLoadingState.setFinish();
  };

  const submitLabel = t("auth.create-admin-account");

  return (
    <AuthPageLayout title={t("auth.setup-title")} description={t("auth.setup-description")}>
      <form className="flex w-full flex-col gap-4" onSubmit={handleFormSubmit}>
        <CredentialFields
          idPrefix="signup"
          username={username}
          password={password}
          passwordAutoComplete="new-password"
          readOnly={actionBtnLoadingState.isLoading}
          onUsernameChange={(value) => {
            setUsername(value);
            setErrorMessage("");
          }}
          onPasswordChange={(value) => {
            setPassword(value);
            setErrorMessage("");
          }}
        />
        {errorMessage && <AuthNotice tone="error">{errorMessage}</AuthNotice>}
        <Button variant="primary" type="submit" loading={actionBtnLoadingState.isLoading} loadingLabel={submitLabel}>
          {submitLabel}
        </Button>
      </form>
    </AuthPageLayout>
  );
};

export default SignUp;
